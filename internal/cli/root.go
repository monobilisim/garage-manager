// Package cli is the command-line interface of garage-manager.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/monobilisim/garage-manager/internal/config"
	"github.com/monobilisim/garage-manager/internal/service"
	"github.com/monobilisim/garage-manager/internal/tui"
)

type app struct {
	configPath string
	jsonOut    bool
	dryRun     bool
	yes        bool
	cfg        *config.Config
	svc        *service.Service
}

// exitError carries a specific exit code (used by audit).
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit %d", e.code) }

func Execute(version string) int {
	a := &app{}
	root := &cobra.Command{
		Use:           "garage-manager",
		Short:         "Manage a Garage S3 cluster: buckets, keys, quotas and cluster operations",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.load(); err != nil {
				return err
			}
			return tui.Run(a.svc)
		},
	}
	pf := root.PersistentFlags()
	pf.StringVar(&a.configPath, "config", "", "config file (default: $GARAGE_MANAGER_CONFIG, ~/.config/garage-manager/config.yaml, /etc/garage-manager.yaml)")
	pf.BoolVar(&a.jsonOut, "json", false, "print JSON")
	pf.BoolVar(&a.dryRun, "dry-run", false, "validate and show what would change, change nothing")
	pf.BoolVarP(&a.yes, "yes", "y", false, "do not ask for confirmation")

	root.AddCommand(a.bucketCmd(), a.keyCmd(), a.provisionCmd(), a.clusterCmd(), a.tokenCmd(), a.auditCmd(), a.apiCmd(), a.serveCmd(), a.configCmd())

	if err := root.Execute(); err != nil {
		var ee exitError
		if errors.As(err, &ee) {
			return ee.code
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}

func (a *app) load() error {
	cfg, err := config.Load(a.configPath)
	if err != nil {
		return err
	}
	a.cfg = cfg
	a.svc, err = service.New(cfg)
	return err
}

// needSvc is a PersistentPreRunE for commands that talk to Garage.
func (a *app) needSvc(*cobra.Command, []string) error { return a.load() }

func ctx() context.Context { return context.Background() }

func (a *app) printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func table() *tabwriter.Writer { return tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0) }

// confirm asks for "yes" unless --yes is set.
func (a *app) confirm(prompt string) error {
	if a.yes {
		return nil
	}
	fmt.Fprintf(os.Stderr, "%s Type 'yes' to continue: ", prompt)
	var s string
	fmt.Scanln(&s)
	if s != "yes" {
		return errors.New("aborted")
	}
	return nil
}

func warn(msgs []string) {
	for _, m := range msgs {
		fmt.Fprintln(os.Stderr, "warning:", m)
	}
}
