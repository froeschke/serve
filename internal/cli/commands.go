package cli

import (
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/froeschke/serve/internal/app"
	"github.com/froeschke/serve/internal/doctor"
	"github.com/froeschke/serve/internal/plan"
)

func newUpCommand(opts *Options) *cobra.Command {
	var up app.UpOptions
	cmd := &cobra.Command{
		Use:   "up [path]",
		Short: "Start the environment (safe to re-run)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			up.Target = targetArg(opts, args)
			result, err := a.Up(cmd.Context(), up)
			if handled, outErr := emitGroupOutcome(ui, opts, result, err); handled {
				return outErr
			}
			if err != nil {
				return err
			}
			ui.Success("%s is running", result.Domain)
			printURLs(ui, result.URLs)
			if result.DashboardURL != "" {
				ui.Info("dashboard %s", result.DashboardURL)
			}
			printDiagnostics(ui, result.Diagnostics)
			for _, note := range result.Notes {
				ui.Warn("%s", note)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&up.Build, "build", false, "rebuild the PHP image before starting")
	cmd.Flags().BoolVar(&up.Open, "open", false, "open the application URL in the browser")
	cmd.Flags().BoolVar(&up.AllowRemote, "allow-remote", false, "keep a non-local database instead of failing")
	return cmd
}

func newDownCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "down [path]",
		Short: "Stop the environment while keeping all data",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			c, err := a.Down(cmd.Context(), app.DownOptions{Target: targetArg(opts, args)})
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(map[string]any{
					"projectId":     c.Plan.ProjectID,
					"domain":        c.Plan.Domain,
					"status":        "stopped",
					"dataPreserved": true,
				})
			}
			ui.Success("Stopped %s (data preserved)", c.Plan.Domain)
			return nil
		},
	}
	return cmd
}

func newPoweroffCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:     "poweroff",
		Aliases: []string{"shutdown"},
		Short:   "Stop every Serve environment, the shared proxy and the dashboard",
		Long: "Stop every registered environment, the shared Traefik proxy and the dashboard process. " +
			"Generated files, the registry and data volumes are preserved; run `serve up` to start an environment again.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			result, powerErr := a.Poweroff(cmd.Context())
			if opts.JSON {
				if result != nil {
					if emitErr := ui.EmitJSON(result); emitErr != nil {
						return emitErr
					}
				}
				return powerErr
			}
			if result != nil {
				stopped := 0
				for _, project := range result.Projects {
					if project.Stopped {
						stopped++
					}
				}
				if powerErr != nil {
					ui.Warn("Serve stopped %d project(s); some resources could not be stopped", stopped)
				} else {
					ui.Success("Serve is powered off (%d project(s) stopped)", stopped)
					ui.Info("proxy %s, dashboard %s", boolText(result.Proxy), boolText(result.Dashboard))
				}
			}
			return powerErr
		},
	}
}

func newRestartCommand(opts *Options) *cobra.Command {
	var up app.UpOptions
	var service string
	cmd := &cobra.Command{
		Use:   "restart [path]",
		Short: "Restart the environment or one service without deleting data",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			up.Target = targetArg(opts, args)
			if service != "" {
				if err := a.RestartService(cmd.Context(), up.Target, service); err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]string{"service": service, "status": "restarted"})
				}
				ui.Success("Restarted %s", service)
				return nil
			}
			result, err := a.Restart(cmd.Context(), up)
			if handled, outErr := emitGroupOutcome(ui, opts, result, err); handled {
				return outErr
			}
			if err != nil {
				return err
			}
			ui.Success("%s restarted", result.Domain)
			printURLs(ui, result.URLs)
			if result.DashboardURL != "" {
				ui.Info("dashboard %s", result.DashboardURL)
			}
			printDiagnostics(ui, result.Diagnostics)
			return nil
		},
	}
	cmd.Flags().StringVar(&service, "service", "", "restart one service instead of the whole stack")
	cmd.Flags().BoolVar(&up.Build, "build", false, "rebuild the PHP image before starting")
	cmd.Flags().BoolVar(&up.Open, "open", false, "open the application URL in the browser")
	cmd.Flags().BoolVar(&up.AllowRemote, "allow-remote", false, "keep a non-local database instead of failing")
	return cmd
}

func newStatusCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "status [path]",
		Short: "Show the environment status",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			report, err := a.Status(cmd.Context(), targetArg(opts, args))
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(report)
			}
			printStatus(ui, report)
			return nil
		},
	}
}

func printStatus(ui *UI, report *app.StatusReport) {
	ui.Printf("%s (%s)\n", report.Name, report.ProjectID)
	ui.Printf("  root     %s\n", report.Root)
	ui.Printf("  url      %s\n", report.URLs["app"])
	ui.Printf("  status   %s\n", report.Status)
	if report.Proxy.Running {
		ui.Printf("  proxy    running (https://localhost:%d)\n", report.Proxy.HTTPSPort)
	} else {
		ui.Printf("  proxy    stopped\n")
	}
	ui.Printf("  dashboard %s\n", boolText(report.Proxy.Dashboard.Running))
	if report.DockerError != "" {
		ui.Printf("  docker   %s\n", report.DockerError)
		return
	}
	if len(report.Services) > 0 {
		ui.Printf("  services\n")
		for _, svc := range report.Services {
			state := svc.State
			if svc.Health != "" {
				state += "/" + svc.Health
			}
			ui.Printf("    %-10s %s\n", svc.ID, state)
		}
	}
}

func newLogsCommand(opts *Options) *cobra.Command {
	var logs app.LogsOptions
	cmd := &cobra.Command{
		Use:   "logs [service...]",
		Short: "Stream container logs",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			logs.Services = args
			return a.Logs(cmd.Context(), logs)
		},
	}
	cmd.Flags().BoolVarP(&logs.Follow, "follow", "f", false, "follow log output")
	cmd.Flags().StringVar(&logs.Tail, "tail", "200", "number of lines to show")
	return cmd
}

func newExecCommand(opts *Options) *cobra.Command {
	var service string
	var noTTY bool
	cmd := &cobra.Command{
		Use:   "exec [--service name] -- <command>",
		Short: "Run a command inside the application container",
		Args:  cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			return a.Exec(cmd.Context(), targetArg(opts, nil), service, args, !noTTY)
		},
	}
	cmd.Flags().StringVar(&service, "service", "php", "service to execute in")
	cmd.Flags().BoolVar(&noTTY, "no-tty", false, "disable pseudo-terminal allocation")
	return cmd
}

func newShellCommand(opts *Options) *cobra.Command {
	var service string
	cmd := &cobra.Command{
		Use:   "shell",
		Short: "Open an interactive shell in the application container",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			return a.Exec(cmd.Context(), targetArg(opts, nil), service, []string{"bash"}, true)
		},
	}
	cmd.Flags().StringVar(&service, "service", "php", "service to open a shell in")
	return cmd
}

func newOpenCommand(opts *Options) *cobra.Command {
	var service string
	cmd := &cobra.Command{
		Use:   "open [path]",
		Short: "Open the application URL in the browser",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			url, err := a.OpenService(cmd.Context(), targetArg(opts, args), service)
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(map[string]string{"url": url})
			}
			ui.Success("Opened %s", url)
			return nil
		},
	}
	cmd.Flags().StringVar(&service, "service", "app", "URL to open: app, mail, s3, or the Node framework (nuxt, next, vite; node also works)")
	return cmd
}

func newTunnelCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tunnel [service]",
		Short: "Start or stop a Cloudflare quick tunnel",
		Long: "Start a Cloudflare quick tunnel in a Docker container and print its public URL. " +
			"The service defaults to the primary application service (web). The tunnel keeps running " +
			"until it is stopped with `serve tunnel stop` or the environment is stopped with `serve down`.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			service := ""
			if len(args) > 0 {
				service = args[0]
			}
			result, err := a.StartTunnel(cmd.Context(), targetArg(opts, nil), service)
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(result)
			}
			ui.Success("Cloudflare tunnel is running for %s", result.Service)
			ui.Info("%-6s %s", "url", result.URL)
			return nil
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "stop",
		Short: "Stop the Cloudflare quick tunnel",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			result, err := a.StopTunnel(cmd.Context(), targetArg(opts, nil))
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(result)
			}
			if result.Stopped {
				ui.Success("Cloudflare tunnel stopped")
			} else {
				ui.Info("No Cloudflare tunnel is running")
			}
			return nil
		},
	})
	return cmd
}

func newPlanCommand(opts *Options) *cobra.Command {
	var allowRemote bool
	cmd := &cobra.Command{
		Use:   "plan [path]",
		Short: "Print the runtime plan without side effects",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			report, err := a.Plan(cmd.Context(), targetArg(opts, args), allowRemote)
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(report.Plan.Redacted())
			}
			printPlan(ui, report.Plan)
			printDiagnostics(ui, report.Diagnostics)
			return nil
		},
	}
	cmd.Flags().BoolVar(&allowRemote, "allow-remote", false, "keep a non-local database instead of failing")
	return cmd
}

func printPlan(ui *UI, p *plan.RuntimePlan) {
	ui.Printf("%s (%s)\n", p.Domain, p.ProjectID)
	ui.Printf("  root       %s\n", p.Root)
	ui.Printf("  framework  %s\n", p.Framework)
	ui.Printf("  php        %s (%s)\n", p.PHP.Version, p.PHP.Image)
	if p.Database.Driver != "" {
		ui.Printf("  database   %s %s\n", p.Database.Driver, p.Database.Version)
	}
	if p.Node.Enabled {
		detail := fmt.Sprintf("%s (%s)", p.Node.Version, p.Node.PackageManager)
		if p.Node.Directory != "" && p.Node.Directory != p.Node.DevServer {
			detail += " in " + p.Node.Directory
		}
		if p.Node.DevServer != "" {
			detail += ", " + p.Node.DevServer
		}
		ui.Printf("  node       %s\n", detail)
	}
	if len(p.URLs) > 0 {
		ui.Printf("  urls\n")
		keys := make([]string, 0, len(p.URLs))
		for key := range p.URLs {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			ui.Printf("    %-6s %s\n", key, p.URLs[key])
		}
	}
	ui.Printf("  services\n")
	for _, svc := range p.Services {
		image := svc.Image
		if svc.Build {
			image = "build"
		}
		ui.Printf("    %-12s %s\n", svc.ID, image)
	}
}

func emitGroupOutcome(ui *UI, opts *Options, result *app.UpResult, startErr error) (bool, error) {
	if opts.JSON {
		if result != nil {
			if err := ui.EmitJSON(result); err != nil {
				return true, err
			}
		}
		return true, startErr
	}
	if result != nil && result.Group != nil {
		for _, member := range result.Group.Members {
			if member.Error != "" {
				ui.Warn("%s failed: %s", member.Name, member.Error)
				continue
			}
			ui.Success("%s is running", member.Domain)
			if member.URL != "" {
				ui.Info("  %s", member.URL)
			}
		}
		return true, startErr
	}
	return false, nil
}

func printURLs(ui *UI, urls map[string]string) {
	keys := make([]string, 0, len(urls))
	for key := range urls {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		ui.Info("%-6s %s", key, urls[key])
	}
}

func printDiagnostics(ui *UI, diagnostics []plan.Diagnostic) {
	for _, d := range diagnostics {
		message := d.Message
		if d.Fix != "" {
			message += " (" + d.Fix + ")"
		}
		switch d.Level {
		case plan.LevelError:
			ui.Warn("error: %s", message)
		case plan.LevelWarn:
			ui.Warn("%s", message)
		default:
			ui.Info("%s", message)
		}
	}
}

func newDoctorCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check Docker, ports, certificates and Serve's storage",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			report := doctor.Run(cmd.Context(), a.Paths, a.Global, a.Docker)
			if opts.JSON {
				if err := ui.EmitJSON(report); err != nil {
					return err
				}
			} else {
				for _, check := range report.Checks {
					marker := "✓"
					switch check.Level {
					case doctor.Warn:
						marker = "!"
					case doctor.Error:
						marker = "✗"
					}
					ui.Printf("%s %-14s %s\n", marker, check.Name, check.Message)
					if check.Fix != "" && check.Level != doctor.OK {
						ui.Printf("  %-14s fix: %s\n", "", check.Fix)
					}
				}
			}
			if !report.Healthy {
				return fmt.Errorf("doctor found problems: %s", report.Summary())
			}
			return nil
		},
	}
}
