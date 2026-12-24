package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/monobilisim/garage-manager/internal/garage"
	"github.com/monobilisim/garage-manager/internal/service"
	"github.com/monobilisim/garage-manager/internal/size"
)

func parsePerm(s string) (garage.Perm, error) {
	var p garage.Perm
	for _, c := range strings.ToLower(s) {
		switch c {
		case 'r':
			p.Read = true
		case 'w':
			p.Write = true
		case 'o':
			p.Owner = true
		default:
			return p, fmt.Errorf("invalid permission %q (use r, w, o)", s)
		}
	}
	return p, nil
}

func quotaText(b *garage.Bucket) string {
	if b.Quotas.MaxSize == nil {
		return "no quota"
	}
	return fmt.Sprintf("%s (%d%%)", size.Format(*b.Quotas.MaxSize), service.UsagePercent(b))
}

func (a *app) bucketCmd() *cobra.Command {
	c := &cobra.Command{Use: "bucket", Aliases: []string{"b"}, Short: "Manage buckets", PersistentPreRunE: a.needSvc}

	var unlimitedOnly bool
	var sortBy string
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List buckets with usage and quota", RunE: func(*cobra.Command, []string) error {
		bs, err := a.svc.C.ListBucketsInfo(ctx())
		if err != nil {
			return err
		}
		if unlimitedOnly {
			bs = slices.DeleteFunc(bs, func(b garage.Bucket) bool { return b.Quotas.MaxSize != nil })
		}
		slices.SortFunc(bs, func(x, y garage.Bucket) int {
			switch sortBy {
			case "usage":
				// Buckets without a quota (-1) come first.
				px, py := service.UsagePercent(&x), service.UsagePercent(&y)
				if px < 0 || py < 0 {
					return px - py
				}
				return py - px
			case "size":
				return int(y.Bytes - x.Bytes)
			case "created":
				return y.Created.Compare(x.Created)
			}
			return strings.Compare(x.Name(), y.Name())
		})
		if a.jsonOut {
			return a.printJSON(bs)
		}
		w := table()
		fmt.Fprintln(w, "NAME\tUSED\tQUOTA\tOBJECTS\tKEYS\tWEBSITE")
		for i := range bs {
			b := &bs[i]
			web := ""
			if b.WebsiteAccess {
				web = "on"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%s\n", b.Name(), size.Format(b.Bytes), quotaText(b), b.Objects, len(b.Keys), web)
		}
		return w.Flush()
	}}
	list.Flags().BoolVar(&unlimitedOnly, "unlimited", false, "only buckets without a size quota")
	list.Flags().StringVar(&sortBy, "sort", "name", "name|usage|size|created (usage lists buckets without quota first)")

	info := &cobra.Command{Use: "info <bucket>", Short: "Show a bucket", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		b, err := a.svc.C.GetBucket(ctx(), args[0])
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(b)
		}
		maxObj := "none"
		if b.Quotas.MaxObjects != nil {
			maxObj = fmt.Sprint(*b.Quotas.MaxObjects)
		}
		fmt.Printf("Name:        %s\nID:          %s\nAliases:     %s\nCreated:     %s\nUsed:        %s, %d objects\nQuota:       %s, max objects %s\nUnfinished:  %d uploads, %s in multipart\nWebsite:     %v\n",
			b.Name(), b.ID, strings.Join(b.GlobalAliases, ", "), b.Created.Format(time.DateTime), size.Format(b.Bytes), b.Objects,
			quotaText(b), maxObj, b.UnfinishedUploads, size.Format(b.UnfinishedMultipartUploadBytes), b.WebsiteAccess)
		fmt.Println("Keys:")
		for _, k := range b.Keys {
			fmt.Printf("  %s  %s  %s\n", k.Permissions, k.AccessKeyID, k.Name)
		}
		return nil
	}}

	var in service.CreateBucketInput
	var perm string
	create := &cobra.Command{Use: "create <bucket>", Short: "Create a bucket with a quota", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		in.Name = args[0]
		p, err := parsePerm(perm)
		if err != nil {
			return err
		}
		in.Perm = p
		return a.createBucket(in)
	}}
	f := create.Flags()
	f.StringVar(&in.Quota, "quota", "", "size quota, e.g. 500GiB or 1T (default from limits.quota.default)")
	f.BoolVar(&in.Unlimited, "no-quota", false, "create without a size quota (only if limits.quota.required is false)")
	f.Int64Var(&in.MaxObjects, "max-objects", 0, "object count quota")
	f.StringVar(&in.Key, "key", "", "existing key (id or name) to grant access")
	f.BoolVar(&in.NewKey, "new-key", false, "create a key named after the bucket")
	f.StringVar(&perm, "perm", "rw", "permissions for the key: r, w, o")

	var maxSize string
	var maxObjects int64
	var noQuota bool
	quota := &cobra.Command{Use: "quota <bucket>", Short: "Set a bucket's quota", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		if a.dryRun {
			_, err := service.ResolveQuota(a.cfg.Limits.Quota, maxSize, noQuota, maxObjects)
			if err == nil {
				fmt.Println("ok: quota is within limits")
			}
			return err
		}
		b, err := a.svc.SetQuota(ctx(), args[0], maxSize, noQuota, maxObjects)
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(b)
		}
		fmt.Printf("%s: quota %s\n", b.Name(), quotaText(b))
		return nil
	}}
	quota.Flags().StringVar(&maxSize, "max-size", "", "size quota, e.g. 1TiB")
	quota.Flags().Int64Var(&maxObjects, "max-objects", 0, "object count quota")
	quota.Flags().BoolVar(&noQuota, "no-quota", false, "remove the size quota (only if limits.quota.required is false)")

	del := &cobra.Command{Use: "delete <bucket>", Aliases: []string{"rm"}, Short: "Delete an empty bucket", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		if a.dryRun {
			return nil
		}
		if err := a.confirm(fmt.Sprintf("Delete bucket %s?", args[0])); err != nil {
			return err
		}
		return a.svc.DeleteBucket(ctx(), args[0])
	}}

	alias := &cobra.Command{Use: "alias <add|rm> <bucket> <alias>", Short: "Add or remove a global alias", Args: cobra.ExactArgs(3), RunE: func(_ *cobra.Command, args []string) error {
		b, err := a.svc.C.GetBucket(ctx(), args[1])
		if err != nil {
			return err
		}
		switch args[0] {
		case "add":
			return a.svc.C.AddBucketAlias(ctx(), b.ID, args[2])
		case "rm":
			return a.svc.C.RemoveBucketAlias(ctx(), b.ID, args[2])
		}
		return fmt.Errorf("use add or rm")
	}}

	var index, errDoc string
	website := &cobra.Command{Use: "website <bucket> <on|off>", Short: "Enable or disable website access (Garage's public read)", Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error {
		b, err := a.svc.C.GetBucket(ctx(), args[0])
		if err != nil {
			return err
		}
		wa := &garage.WebsiteAccessUpdate{Enabled: args[1] == "on"}
		if wa.Enabled && !b.WebsiteAccess {
			if err := a.confirm(fmt.Sprintf("Objects in %s become publicly readable on the web endpoint.", b.Name())); err != nil {
				return err
			}
		}
		if wa.Enabled {
			wa.IndexDocument = &index
			if errDoc != "" {
				wa.ErrorDocument = &errDoc
			}
		}
		_, err = a.svc.C.UpdateBucket(ctx(), b.ID, garage.UpdateBucketRequest{WebsiteAccess: wa})
		return err
	}}
	website.Flags().StringVar(&index, "index", "index.html", "index document")
	website.Flags().StringVar(&errDoc, "error", "", "error document")

	cleanup := &cobra.Command{Use: "cleanup-uploads <bucket>", Short: "Abort incomplete uploads older than --older-than", Args: cobra.ExactArgs(1)}
	olderThan := cleanup.Flags().Duration("older-than", 7*24*time.Hour, "age, e.g. 168h")
	cleanup.RunE = func(_ *cobra.Command, args []string) error {
		b, err := a.svc.C.GetBucket(ctx(), args[0])
		if err != nil {
			return err
		}
		n, err := a.svc.C.CleanupIncompleteUploads(ctx(), b.ID, *olderThan)
		if err == nil {
			fmt.Printf("%d uploads deleted\n", n)
		}
		return err
	}

	c.AddCommand(list, info, create, quota, del, alias, website, cleanup,
		a.rulesCmd("cors", "CORS rules", func(b *garage.Bucket) json.RawMessage { return b.CorsRules },
			func(r json.RawMessage) garage.UpdateBucketRequest { return garage.UpdateBucketRequest{CorsRules: r} }),
		a.rulesCmd("lifecycle", "lifecycle rules", func(b *garage.Bucket) json.RawMessage { return b.LifecycleRules },
			func(r json.RawMessage) garage.UpdateBucketRequest {
				return garage.UpdateBucketRequest{LifecycleRules: r}
			}))
	return c
}

// rulesCmd builds "show | set -f file.json | clear" for CORS and lifecycle rules (Garage JSON format).
func (a *app) rulesCmd(name, what string, get func(*garage.Bucket) json.RawMessage, set func(json.RawMessage) garage.UpdateBucketRequest) *cobra.Command {
	var file string
	c := &cobra.Command{Use: name + " <bucket> <show|set|clear>", Short: "Show or change " + what, Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error {
		b, err := a.svc.C.GetBucket(ctx(), args[0])
		if err != nil {
			return err
		}
		var rules json.RawMessage
		switch args[1] {
		case "show":
			r := get(b)
			if len(r) == 0 {
				r = json.RawMessage("[]")
			}
			return a.printJSON(r)
		case "clear":
			rules = json.RawMessage("[]")
		case "set":
			if rules, err = os.ReadFile(file); err != nil {
				return err
			}
			if !json.Valid(rules) {
				return fmt.Errorf("%s is not valid JSON", file)
			}
		default:
			return fmt.Errorf("use show, set or clear")
		}
		_, err = a.svc.C.UpdateBucket(ctx(), b.ID, set(rules))
		return err
	}}
	c.Flags().StringVarP(&file, "file", "f", "", "JSON file with the rules")
	return c
}

func (a *app) createBucket(in service.CreateBucketInput) error {
	if a.dryRun {
		q, warnings, err := a.svc.ValidateBucket(in)
		if err != nil {
			return err
		}
		warn(warnings)
		fmt.Printf("ok: would create %s with quota %s\n", in.Name, map[bool]string{true: size.Format(derefOr(q.MaxSize)), false: "none"}[q.MaxSize != nil])
		return nil
	}
	res, err := a.svc.CreateBucket(ctx(), in)
	if res != nil {
		warn(res.Warnings)
	}
	if err != nil {
		return err
	}
	if a.jsonOut {
		return a.printJSON(res)
	}
	fmt.Printf("Bucket:  %s (quota %s)\n", res.Bucket.Name(), quotaText(res.Bucket))
	if res.Key != nil {
		fmt.Printf("Key:     %s (%s)\n", res.Key.AccessKeyID, res.Key.Name)
		if res.Key.SecretAccessKey != nil {
			fmt.Printf("Secret:  %s\n", *res.Key.SecretAccessKey)
			fmt.Println("The secret is shown only now.")
		}
		if a.cfg.S3Endpoint != "" {
			fmt.Printf("Endpoint: %s  Region: %s\n", a.cfg.S3Endpoint, a.cfg.Region)
		}
	}
	return nil
}

func derefOr(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func (a *app) provisionCmd() *cobra.Command {
	in := service.CreateBucketInput{NewKey: true, Perm: garage.Perm{Read: true, Write: true}}
	c := &cobra.Command{Use: "provision <bucket>", Short: "Create a bucket, a key with the same name and read/write access", Args: cobra.ExactArgs(1), PersistentPreRunE: a.needSvc,
		RunE: func(_ *cobra.Command, args []string) error {
			in.Name = args[0]
			return a.createBucket(in)
		}}
	c.Flags().StringVar(&in.Quota, "quota", "", "size quota, e.g. 500GiB")
	c.Flags().Int64Var(&in.MaxObjects, "max-objects", 0, "object count quota")
	return c
}
