package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/monobilisim/garage-manager/internal/config"
)

func (a *app) configCmd() *cobra.Command {
	c := &cobra.Command{Use: "config", Short: "Show or create the config file"}
	show := &cobra.Command{Use: "show", Short: "Print the active config (token hidden)", RunE: func(*cobra.Command, []string) error {
		cfg, err := config.Load(a.configPath)
		if err != nil {
			return err
		}
		if cfg.Token != "" {
			cfg.Token = "***"
		}
		fmt.Fprintln(os.Stderr, "# "+cfg.Path())
		return yaml.NewEncoder(os.Stdout).Encode(cfg)
	}}
	initCmd := &cobra.Command{Use: "init", Short: "Write a config file with default limits", RunE: func(*cobra.Command, []string) error {
		cfg, err := config.Load(a.configPath)
		if err != nil {
			return err
		}
		if _, err := os.Stat(cfg.Path()); err == nil {
			return fmt.Errorf("%s already exists", cfg.Path())
		}
		if err := cfg.Save(); err != nil {
			return err
		}
		fmt.Println("wrote", cfg.Path())
		return nil
	}}
	c.AddCommand(show, initCmd)
	return c
}
