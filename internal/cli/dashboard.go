package cli

import (
	"errors"
	"fmt"
	"net"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/froeschke/serve/internal/app"
	"github.com/froeschke/serve/internal/dashboard"
	"github.com/froeschke/serve/internal/proxy"
)

func newDashboardCommand(opts *Options) *cobra.Command {
	var host string
	var port int
	var open bool
	var internal bool
	cmd := &cobra.Command{
		Use:   "dashboard",
		Short: "Open the proxy-served project dashboard",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			if internal {
				if err := validateDashboardHost(host); err != nil {
					return err
				}
				if port < 0 || port > 65535 {
					return fmt.Errorf("dashboard port %d is out of range", port)
				}
				addr := net.JoinHostPort(host, strconv.Itoa(port))
				server := &dashboard.Server{Addr: addr, Source: a}
				return server.Serve(cmd.Context(), nil)
			}
			if _, err := proxy.New(a.Paths, a.Global, a.Docker).Ensure(cmd.Context()); err != nil {
				return err
			}
			if !dashboard.Healthy(dashboard.DefaultPort) {
				return errors.New("dashboard did not become ready")
			}
			if opts.JSON {
				_ = ui.EmitJSON(map[string]string{"url": dashboard.PublicURL, "status": "running"})
			} else {
				ui.Success("Dashboard: %s", dashboard.PublicURL)
			}
			if open {
				if err := app.OpenURL(dashboard.PublicURL); err != nil {
					ui.Warn("could not open browser: %v", err)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&open, "open", false, "open the dashboard in the browser")
	cmd.Flags().BoolVar(&internal, "internal", false, "run the dashboard server in the foreground")
	cmd.Flags().StringVar(&host, "host", "127.0.0.1", "internal loopback host")
	cmd.Flags().IntVar(&port, "port", dashboard.DefaultPort, "internal dashboard port")
	_ = cmd.Flags().MarkHidden("internal")
	_ = cmd.Flags().MarkHidden("host")
	_ = cmd.Flags().MarkHidden("port")
	return cmd
}

func validateDashboardHost(host string) error {
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("dashboard must bind to a loopback address (127.0.0.1, ::1 or localhost)")
	}
	return nil
}
