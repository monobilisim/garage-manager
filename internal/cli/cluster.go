package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/monobilisim/garage-manager/internal/service"
	"github.com/monobilisim/garage-manager/internal/size"
)

func (a *app) clusterCmd() *cobra.Command {
	c := &cobra.Command{Use: "cluster", Short: "Cluster health, nodes and layout", PersistentPreRunE: a.needSvc}

	status := &cobra.Command{Use: "status", Short: "Health and nodes", RunE: func(*cobra.Command, []string) error {
		h, err := a.svc.C.ClusterHealth(ctx())
		if err != nil {
			return err
		}
		st, err := a.svc.C.ClusterStatus(ctx())
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(map[string]any{"health": h, "status": st})
		}
		fmt.Printf("Health: %s  storage nodes %d/%d up  partitions %d/%d quorum  layout v%d\n\n",
			h.Status, h.StorageNodesUp, h.StorageNodes, h.PartitionsQuorum, h.Partitions, st.LayoutVersion)
		w := table()
		fmt.Fprintln(w, "HOSTNAME\tID\tZONE\tCAPACITY\tDATA FREE\tRESYNC\tSTATE")
		for _, n := range st.Nodes {
			zone, capacity, free, resync := "-", "-", "-", "-"
			if n.Role != nil {
				zone = n.Role.Zone
				if n.Role.Capacity != nil {
					capacity = size.Format(*n.Role.Capacity)
				}
			}
			if n.DataPartition != nil && n.DataPartition.Total > 0 {
				free = fmt.Sprintf("%s (%d%%)", size.Format(n.DataPartition.Available), n.DataPartition.Available*100/n.DataPartition.Total)
			}
			if n.ResyncQueueLen != nil {
				resync = fmt.Sprint(*n.ResyncQueueLen)
			}
			state := "up"
			switch {
			case !n.IsUp:
				state = "down"
			case n.Draining:
				state = "draining"
			case n.Role == nil:
				state = "no role"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", deref(n.Hostname), n.ID[:16], zone, capacity, free, resync, state)
		}
		return w.Flush()
	}}

	stats := &cobra.Command{Use: "stats", Short: "Cluster statistics", RunE: func(*cobra.Command, []string) error {
		s, err := a.svc.C.ClusterStatistics(ctx())
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(s)
		}
		fmt.Print(s.Freeform)
		return nil
	}}

	// Layout and the rest of the cluster API go through the generic call with a readable name.
	layout := &cobra.Command{Use: "layout", Short: "Show the cluster layout (changes: garage-manager api UpdateClusterLayout / ApplyClusterLayout)", RunE: func(*cobra.Command, []string) error {
		return a.rawCall("GetClusterLayout", nil, nil)
	}}

	c.AddCommand(status, stats, layout)
	return c
}

func (a *app) tokenCmd() *cobra.Command {
	c := &cobra.Command{Use: "token", Short: "Admin API tokens", PersistentPreRunE: a.needSvc}
	list := &cobra.Command{Use: "list", Aliases: []string{"ls"}, Short: "List admin tokens", RunE: func(*cobra.Command, []string) error {
		ts, err := a.svc.C.ListAdminTokens(ctx())
		if err != nil {
			return err
		}
		if a.jsonOut {
			return a.printJSON(ts)
		}
		w := table()
		fmt.Fprintln(w, "NAME\tID\tEXPIRES\tSCOPE")
		for _, t := range ts {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", t.Name, deref(t.ID), dateOr(t.Expiration, "never"), strings.Join(t.Scope, ","))
		}
		return w.Flush()
	}}
	var scope []string
	var expires string
	create := &cobra.Command{Use: "create <name>", Short: "Create an admin token (secret shown once)", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		body := map[string]any{"name": args[0], "scope": scope}
		if expires != "" {
			body["expiration"] = expires + "T00:00:00Z"
		} else {
			body["neverExpires"] = true
		}
		return a.rawCall("CreateAdminToken", nil, body)
	}}
	create.Flags().StringSliceVar(&scope, "scope", []string{"GetClusterStatus", "GetClusterHealth"}, "admin endpoints the token may call, or *")
	create.Flags().StringVar(&expires, "expires", "", "expiration date, YYYY-MM-DD")
	del := &cobra.Command{Use: "delete <id>", Short: "Delete an admin token", Args: cobra.ExactArgs(1), RunE: func(_ *cobra.Command, args []string) error {
		if err := a.confirm("Delete admin token " + args[0] + "?"); err != nil {
			return err
		}
		return a.rawCall("DeleteAdminToken", url.Values{"id": {args[0]}}, struct{}{})
	}}
	c.AddCommand(list, create, del)
	return c
}

func (a *app) auditCmd() *cobra.Command {
	return &cobra.Command{Use: "audit", Short: "Check buckets, keys, tokens and nodes against the limits (exit 1 warn, 2 crit)", PersistentPreRunE: a.needSvc,
		RunE: func(*cobra.Command, []string) error {
			f, err := a.svc.Audit(ctx())
			if err != nil {
				return err
			}
			if a.jsonOut {
				if f == nil {
					f = []service.Finding{}
				}
				if err := a.printJSON(f); err != nil {
					return err
				}
			} else if len(f) == 0 {
				fmt.Println("No findings.")
			} else {
				w := table()
				fmt.Fprintln(w, "SEVERITY\tKIND\tTARGET\tFINDING")
				for _, x := range f {
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", x.Severity, x.Kind, x.Target, x.Message)
				}
				w.Flush()
			}
			if code := service.ExitCode(f); code > 0 {
				return exitError{code}
			}
			return nil
		}}
}

// apiCmd reaches every Admin API v2 endpoint: layout changes, workers, blocks, repair, snapshots...
func (a *app) apiCmd() *cobra.Command {
	var params []string
	var body string
	c := &cobra.Command{Use: "api <Endpoint>", Short: "Call any Garage Admin API v2 endpoint, e.g. api LaunchRepairOperation -d '{\"repairType\":\"tables\"}'",
		Args: cobra.ExactArgs(1), PersistentPreRunE: a.needSvc, RunE: func(_ *cobra.Command, args []string) error {
			q := url.Values{}
			for _, p := range params {
				k, v, _ := strings.Cut(p, "=")
				q.Add(k, v)
			}
			var b any
			if body != "" {
				if body == "-" {
					data, err := os.ReadFile("/dev/stdin")
					if err != nil {
						return err
					}
					body = string(data)
				}
				if !json.Valid([]byte(body)) {
					return fmt.Errorf("body is not valid JSON")
				}
				b = json.RawMessage(body)
			}
			if a.dryRun {
				fmt.Printf("would call %s %s %s\n", args[0], q.Encode(), body)
				return nil
			}
			if b != nil {
				if err := a.confirm(fmt.Sprintf("POST %s %s %s changes the cluster.", args[0], q.Encode(), body)); err != nil {
					return err
				}
			}
			return a.rawCall(args[0], q, b)
		}}
	c.Flags().StringArrayVarP(&params, "param", "p", nil, "query parameter key=value (repeatable)")
	c.Flags().StringVarP(&body, "data", "d", "", "JSON body (sends POST); - reads stdin")
	return c
}

func (a *app) rawCall(op string, q url.Values, body any) error {
	var out json.RawMessage
	if err := a.svc.C.Call(ctx(), op, q, body, &out); err != nil {
		return err
	}
	if len(out) == 0 {
		return nil
	}
	return a.printJSON(out)
}
