package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/monobilisim/garage-manager/internal/garage"
)

func dateOr(t *time.Time, none string) string {
	if t == nil {
		return none
	}
	return t.Format(time.DateOnly)
}

func (a *app) keyCmd() *cobra.Command {
	c := &cobra.Command{Use: "key", Aliases: []string{"k"}, Short: "Manage access keys", PersistentPreRunE: a.needSvc}

	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List keys", RunE: func(*cobra.Command, []string) error {
		ks, err := a.svc.C.ListKeys(ctx())
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(ks)
		}
		w := table()
		fmt.Fprintln(w, "NAME\tID\tCREATED\tEXPIRES")
		for _, k := range ks {
			exp := dateOr(k.Expiration, "never")
			if k.Expired {
				exp += " (expired)"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", k.Name, k.ID, dateOr(k.Created, ""), exp)
		}
		return w.Flush()
	}}

	var showSecret bool
	info := &cobra.Command{Use: "info <key>", Short: "Show a key (id or name)", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		k, err := a.svc.C.GetKey(ctx(), args[0], showSecret)
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(k)
		}
		fmt.Printf("Name:          %s\nID:            %s\nCreated:       %s\nExpires:       %s\nCreate bucket: %v\n",
			k.Name, k.AccessKeyID, dateOr(k.Created, ""), dateOr(k.Expiration, "never"), k.Permissions.CreateBucket)
		if k.SecretAccessKey != nil {
			fmt.Printf("Secret:        %s\n", *k.SecretAccessKey)
		}
		fmt.Println("Buckets:")
		for _, b := range k.Buckets {
			name := b.ID
			if len(b.GlobalAliases) > 0 {
				name = b.GlobalAliases[0]
			}
			fmt.Printf("  %s  %s\n", b.Permissions, name)
		}
		return nil
	}}
	info.Flags().BoolVar(&showSecret, "show-secret", false, "print the secret key")

	var expires string
	create := &cobra.Command{Use: "create <name>", Short: "Create a key", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		req := garage.UpdateKeyRequest{Name: &args[0]}
		if expires != "" {
			t, err := time.Parse(time.DateOnly, expires)
			if err != nil {
				return err
			}
			req.Expiration = &t
		}
		k, err := a.svc.C.CreateKey(ctx(), req)
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(k)
		}
		fmt.Printf("Key:     %s\nSecret:  %s\nThe secret is shown only now.\n", k.AccessKeyID, deref(k.SecretAccessKey))
		return nil
	}}
	create.Flags().StringVar(&expires, "expires", "", "expiration date, YYYY-MM-DD")

	imp := &cobra.Command{Use: "import <name> <access-key-id> <secret>", Short: "Import an existing key", Args: cobra.ExactArgs(3), RunE: func(_ *cobra.Command, args []string) error {
		k, err := a.svc.C.ImportKey(ctx(), args[0], args[1], args[2])
		if err == nil {
			fmt.Println("imported", k.AccessKeyID)
		}
		return err
	}}

	rename := &cobra.Command{Use: "rename <key> <new-name>", Short: "Rename a key", Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error {
		return a.updateKey(args[0], garage.UpdateKeyRequest{Name: &args[1]})
	}}

	var never bool
	expire := &cobra.Command{Use: "expire <key> [YYYY-MM-DD]", Short: "Set or remove a key's expiration", Args: cobra.RangeArgs(1, 2), RunE: func(_ *cobra.Command, args []string) error {
		if never {
			return a.updateKey(args[0], garage.UpdateKeyRequest{NeverExpires: true})
		}
		if len(args) < 2 {
			return fmt.Errorf("give a date or --never")
		}
		t, err := time.Parse(time.DateOnly, args[1])
		if err != nil {
			return err
		}
		return a.updateKey(args[0], garage.UpdateKeyRequest{Expiration: &t})
	}}
	expire.Flags().BoolVar(&never, "never", false, "never expire")

	createBucketPerm := &cobra.Command{Use: "create-bucket-perm <key> <on|off>", Short: "Allow or deny bucket creation for a key", Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error {
		p := &garage.KeyPerm{CreateBucket: true}
		if args[1] == "on" {
			return a.updateKey(args[0], garage.UpdateKeyRequest{Allow: p})
		}
		return a.updateKey(args[0], garage.UpdateKeyRequest{Deny: p})
	}}

	permCmd := func(use string, allow bool) *cobra.Command {
		var perm string
		cmd := &cobra.Command{Use: use + " <key> <bucket>", Short: map[bool]string{true: "Grant", false: "Revoke"}[allow] + " bucket permissions", Args: cobra.ExactArgs(2), RunE: func(_ *cobra.Command, args []string) error {
			p, err := parsePerm(perm)
			if err != nil {
				return err
			}
			k, err := a.svc.C.GetKey(ctx(), args[0], false)
			if err != nil {
				return err
			}
			b, err := a.svc.C.GetBucket(ctx(), args[1])
			if err != nil {
				return err
			}
			if allow {
				return a.svc.C.AllowBucketKey(ctx(), b.ID, k.AccessKeyID, p)
			}
			if err := a.confirm(fmt.Sprintf("Revoke %s from key %s on %s? Applications using this key may stop working.", p, k.Name, b.Name())); err != nil {
				return err
			}
			return a.svc.C.DenyBucketKey(ctx(), b.ID, k.AccessKeyID, p)
		}}
		cmd.Flags().StringVar(&perm, "perm", "rw", "permissions: r, w, o")
		return cmd
	}

	del := &cobra.Command{Use: "delete <key>", Aliases: []string{"rm"}, Short: "Delete a key", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		k, err := a.svc.C.GetKey(ctx(), args[0], false)
		if err != nil {
			return err
		}
		if a.dryRun {
			fmt.Printf("would delete %s (%s), access to %d buckets\n", k.Name, k.AccessKeyID, len(k.Buckets))
			return nil
		}
		if err := a.confirm(fmt.Sprintf("Delete key %s (%s) with access to %d buckets?", k.Name, k.AccessKeyID, len(k.Buckets))); err != nil {
			return err
		}
		return a.svc.C.DeleteKey(ctx(), k.AccessKeyID)
	}}

	c.AddCommand(list, info, create, imp, rename, expire, createBucketPerm, permCmd("allow", true), permCmd("deny", false), del)
	return c
}

func (a *app) updateKey(idOrName string, req garage.UpdateKeyRequest) error {
	k, err := a.svc.C.GetKey(ctx(), idOrName, false)
	if err != nil {
		return err
	}
	_, err = a.svc.C.UpdateKey(ctx(), k.AccessKeyID, req)
	return err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
