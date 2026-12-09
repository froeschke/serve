package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/froeschke/serve/internal/certs"
	"github.com/froeschke/serve/internal/dashboard"
	"github.com/froeschke/serve/internal/proxy"
)

func newProxyCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "proxy",
		Short: "Manage the shared Traefik HTTPS proxy",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "start",
			Short: "Start the shared proxy",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				if err := proxy.New(a.Paths, a.Global, a.Docker).Start(cmd.Context()); err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]any{"running": true, "dashboard": statusURL()})
				}
				ui.Success("Traefik is running on https://localhost")
				ui.Info("dashboard %s", statusURL())
				return nil
			},
		},
		&cobra.Command{
			Use:   "stop",
			Short: "Stop the shared proxy",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				if err := proxy.New(a.Paths, a.Global, a.Docker).Stop(cmd.Context()); err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]bool{"running": false})
				}
				ui.Success("Traefik stopped")
				return nil
			},
		},
		&cobra.Command{
			Use:   "restart",
			Short: "Recreate the shared proxy",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				if err := proxy.New(a.Paths, a.Global, a.Docker).Restart(cmd.Context()); err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]any{"running": true, "dashboard": statusURL()})
				}
				ui.Success("Traefik restarted")
				ui.Info("dashboard %s", statusURL())
				return nil
			},
		},
		&cobra.Command{
			Use:   "status",
			Short: "Show the shared proxy status",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				status, err := proxy.New(a.Paths, a.Global, a.Docker).Status(cmd.Context())
				if err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(status)
				}
				state := "stopped"
				if status.Running {
					state = "running"
				}
				ui.Printf("proxy    %s\n", state)
				ui.Printf("https    https://localhost:%d\n", status.HTTPSPort)
				ui.Printf("dashboard %s (%s)\n", dashboard.PublicURL, boolText(status.Dashboard.Running))
				ui.Printf("cert     %s (trusted: %t)\n", status.Cert.Provider, status.Cert.Trusted)
				return nil
			},
		},
	)
	return cmd
}

func statusURL() string {
	return dashboard.PublicURL
}

func boolText(value bool) string {
	if value {
		return "running"
	}
	return "stopped"
}

func newCertsCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "certs",
		Short: "Manage Serve's local HTTPS certificate",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: "Show certificate provider, expiry and trust state",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				result, err := certs.New(a.Paths, a.Global).Status(cmd.Context())
				if err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(result)
				}
				ui.Printf("provider  %s\n", result.Provider)
				ui.Printf("cert      %s\n", result.CertPath)
				ui.Printf("trusted   %t\n", result.Trusted)
				if !result.Expires.IsZero() {
					ui.Printf("expires   %s\n", result.Expires.Format("2006-01-02"))
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "renew",
			Short: "Regenerate the leaf certificate",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				result, err := certs.New(a.Paths, a.Global).Renew(cmd.Context())
				if err != nil {
					return err
				}
				manager := proxy.New(a.Paths, a.Global, a.Docker)
				if status, err := manager.Status(cmd.Context()); err == nil && status.Running {
					if err := manager.Restart(cmd.Context()); err != nil {
						ui.Warn("certificate renewed, but Traefik could not be restarted: %v", err)
					}
				}
				if opts.JSON {
					return ui.EmitJSON(result)
				}
				ui.Success("Certificate renewed (%s)", result.Provider)
				for _, note := range result.Notes {
					ui.Warn("%s", note)
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "trust",
			Short: "Install Serve's local CA in the host trust store",
			Long:  "Install Serve's local CA in the host trust store. This may prompt for your password. Serve never edits /etc/hosts or configures DNS.",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				manager := certs.New(a.Paths, a.Global)
				if _, err := manager.Ensure(cmd.Context()); err != nil {
					return fmt.Errorf("generate Serve's local certificate: %w", err)
				}
				if err := manager.Trust(cmd.Context()); err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]bool{"trusted": true})
				}
				ui.Success("Serve's local CA is trusted")
				return nil
			},
		},
	)
	return cmd
}
