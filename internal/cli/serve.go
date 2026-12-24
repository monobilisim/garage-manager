package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/monobilisim/garage-manager/internal/api"
)

func (a *app) serveCmd() *cobra.Command {
	var listen string
	c := &cobra.Command{Use: "serve", Short: "Serve buckets, keys, cluster and audit as read-only JSON over HTTP", PersistentPreRunE: a.needSvc,
		RunE: func(cmd *cobra.Command, _ []string) error {
			token, err := a.cfg.APIToken()
			if err != nil {
				return err
			}
			o := api.Options{Listen: a.cfg.API.Listen, Token: token, AllowedNetworks: a.cfg.API.AllowedNetworks}
			if listen != "" {
				o.Listen = listen
			}
			fmt.Fprintln(os.Stderr, "listening on", o.Listen)
			return api.Serve(a.svc, o)
		},
	}
	c.Flags().StringVar(&listen, "listen", "", "listen address (default api.listen, 127.0.0.1:8080)")
	return c
}
