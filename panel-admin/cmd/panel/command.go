package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/spf13/cobra"
)

// Set with -ldflags '-X main.version=vX.Y.Z' for release builds.
var version = "dev"

func newRootCommand(runServer func(context.Context, config.Config) error) *cobra.Command {
	var file string
	root := &cobra.Command{Use: "panel", Short: "Panel Admin node administration server", Version: version, Args: cobra.NoArgs, SilenceUsage: true, SilenceErrors: true}
	root.SetVersionTemplate("Panel Admin {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	flags := root.PersistentFlags()
	flags.StringVarP(&file, "config", "c", "", "Configuration file (.env or YAML); defaults to optional .env in the working directory")
	flags.String("listen", "", "Override the HTTP listen address (serve/config check)")
	flags.String("public-url", "", "Override the public HTTP(S) origin (serve/config check)")
	flags.String("web-dir", "", "Override the frontend directory (serve/config check)")
	load := func() (config.Config, error) { return config.Load(config.Options{File: file, Flags: flags}) }
	serve := func(cmd *cobra.Command, _ []string) error {
		cfg, err := load()
		if err != nil {
			return err
		}
		return runServer(cmd.Context(), cfg)
	}
	root.RunE = serve
	root.AddCommand(&cobra.Command{Use: "serve", Short: "Start the HTTP server and certificate renewal worker", Args: cobra.NoArgs, RunE: serve})
	var output string
	init := &cobra.Command{Use: "init-env", Short: "Create a private environment file with random credentials", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if flags.Changed("config") || flags.Changed("listen") || flags.Changed("public-url") || flags.Changed("web-dir") {
			return errors.New("init-env accepts --output; server configuration flags do not apply")
		}
		return initEnv(output, cmd.OutOrStdout())
	}}
	init.Flags().StringVarP(&output, "output", "o", ".env", "Output file; existing files are never overwritten")
	root.AddCommand(init)
	root.AddCommand(&cobra.Command{Use: "version", Short: "Print the application version", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "Panel Admin %s\n", version)
		return err
	}})
	configuration := &cobra.Command{Use: "config", Short: "Inspect startup configuration", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	configuration.AddCommand(&cobra.Command{Use: "check", Short: "Validate startup settings without opening database or network connections", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if _, err := load(); err != nil {
			return err
		}
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "Configuration is valid. Connectivity and first-start administrator state were not checked.")
		return err
	}})
	root.AddCommand(configuration)

	var adminName, reason string
	adminCmd := &cobra.Command{Use: "admin", Short: "Recover administrator access", Args: cobra.NoArgs}
	reset := &cobra.Command{Use: "reset-mfa", Short: "Reset an administrator factor and revoke all sessions (requires database credentials)", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := load()
		if err != nil {
			return err
		}
		s, err := store.Open(cfg.MySQLDSN, cfg.MasterKey)
		if err != nil {
			return err
		}
		defer s.Close()
		if err = s.ResetAdminMFA(cmd.Context(), adminName, reason); err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Administrator MFA reset; all old sessions revoked.")
		return err
	}}
	reset.Flags().StringVar(&adminName, "name", "admin", "Administrator name")
	reset.Flags().StringVar(&reason, "reason", "", "Reason for the audited offline recovery")
	reset.MarkFlagRequired("reason")
	adminCmd.AddCommand(reset)
	root.AddCommand(adminCmd)
	return root
}
