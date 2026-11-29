package cli

import (
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/froeschke/serve/internal/app"
	"github.com/froeschke/serve/internal/certs"
	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/doctor"
	"github.com/froeschke/serve/internal/project"
)

func newSetupCommand(opts *Options) *cobra.Command {
	var trust bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Check machine prerequisites and optionally trust Serve's local CA",
		Long: "Check Docker, Compose V2, ports, certificates and Serve's storage. " +
			"Use --trust to install Serve's local certificate authority in the host trust store; " +
			"Serve never edits /etc/hosts or configures DNS.",
		Args: cobra.NoArgs,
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
				printDoctor(ui, report)
			}
			if trust {
				manager := certs.New(a.Paths, a.Global)
				if _, err := manager.Ensure(cmd.Context()); err != nil {
					return fmt.Errorf("generate Serve's local certificate: %w", err)
				}
				if err := manager.Trust(cmd.Context()); err != nil {
					return fmt.Errorf("trust Serve's local CA: %w", err)
				}
				if !opts.JSON {
					ui.Success("Serve's local CA is trusted")
				}
			}
			if !report.Healthy {
				return fmt.Errorf("setup found problems: %s", report.Summary())
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&trust, "trust", false, "install Serve's local CA in the host trust store (may prompt for a password)")
	return cmd
}

func printDoctor(ui *UI, report doctor.Report) {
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

func newPSCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "ps [path]",
		Short: "Show this project's containers",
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
			if len(report.Services) == 0 {
				ui.Info("no containers")
				return nil
			}
			for _, svc := range report.Services {
				state := svc.State
				if svc.Health != "" {
					state += "/" + svc.Health
				}
				ui.Printf("%-12s %-20s %s\n", svc.ID, state, svc.Status)
			}
			return nil
		},
	}
}

func newArtisanCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:                "artisan [--] <args...>",
		Short:              "Run php artisan in the PHP container",
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			return a.Exec(cmd.Context(), ".", "php", append([]string{"php", "artisan"}, args...), true)
		},
	}
}

func newComposerCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:                "composer [--] <args...>",
		Short:              "Run Composer in the project or current directory",
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			return a.Composer(cmd.Context(), targetArg(opts, nil), args)
		},
	}
}

func newNPMCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:                "npm [--] <args...>",
		Short:              "Run npm in the project or current directory",
		Args:               cobra.ArbitraryArgs,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			return a.Npm(cmd.Context(), targetArg(opts, nil), args)
		},
	}
}

func newDBCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "db",
		Short: "Database utilities",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "connect [path]",
		Short: "Open an interactive database client",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			return a.DBConnect(cmd.Context(), targetArg(opts, args))
		},
	})
	return cmd
}

func newConfigCommand(opts *Options) *cobra.Command {
	var explain bool
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect, validate and explain the effective configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if explain {
				return showConfigExplanation(cmd, opts)
			}
			return cmd.Help()
		},
	}
	cmd.Flags().BoolVar(&explain, "explain", false, "explain the source of key decisions")
	cmd.AddCommand(
		&cobra.Command{
			Use:   "show [path]",
			Short: "Show effective configuration and plan (redacted)",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				report, err := a.ShowConfig(cmd.Context(), targetArg(opts, args))
				if err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(report)
				}
				ui.Printf("project  %s\n", report.ProjectID)
				ui.Printf("root     %s\n", report.Root)
				if report.ConfigPath != "" {
					ui.Printf("config   %s\n", report.ConfigPath)
				}
				ui.Printf("domain   %s\n", report.Plan.Domain)
				ui.Printf("php      %s\n", report.Plan.PHP.Version)
				ui.Printf("database %s\n", report.Plan.Database.Driver)
				ui.Printf("urls     %s\n", strings.Join(sortedURLs(report.Plan.URLs), " "))
				data, err := yaml.Marshal(report.Config)
				if err != nil {
					return err
				}
				ui.Printf("\n%s", data)
				return nil
			},
		},
		&cobra.Command{
			Use:   "explain [path]",
			Short: "Explain why Serve selected each service",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return showConfigExplanation(cmd, opts, args...)
			},
		},
		&cobra.Command{
			Use:   "validate [path]",
			Short: "Validate serve.yaml without starting anything",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				target := targetArg(opts, args)
				root, err := project.Discover(target)
				if err != nil {
					return err
				}
				canonical, err := project.Canonical(root)
				if err != nil {
					return err
				}
				cfg, path, err := config.LoadProject(canonical)
				if err != nil {
					return err
				}
				ui := &UI{Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr(), JSON: opts.JSON, Quiet: opts.Quiet}
				if opts.JSON {
					return ui.EmitJSON(map[string]any{"valid": true, "path": path, "version": cfg.Version})
				}
				if path == "" {
					ui.Success("No serve.yaml; built-in defaults are valid")
				} else {
					ui.Success("%s is valid", path)
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "compose [path]",
			Short: "Print the merged Compose configuration (redacted)",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				out, err := a.ComposeConfig(cmd.Context(), targetArg(opts, args))
				if err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]string{"compose": string(out)})
				}
				ui.Printf("%s", out)
				return nil
			},
		},
	)
	return cmd
}

func showConfigExplanation(cmd *cobra.Command, opts *Options, args ...string) error {
	target := targetArg(opts, args)
	a, ui, err := newApp(cmd, opts)
	if err != nil {
		return err
	}
	explain, err := a.WhyConfig(cmd.Context(), target)
	if err != nil {
		return err
	}
	if opts.JSON {
		return ui.EmitJSON(explain)
	}
	for _, item := range explain {
		ui.Printf("%-16s %-30s %s\n", item.Key, item.Value, item.Source)
	}
	return nil
}

func sortedURLs(urls map[string]string) []string {
	keys := make([]string, 0, len(urls))
	for _, value := range urls {
		keys = append(keys, value)
	}
	sort.Strings(keys)
	return keys
}

func newDestroyCommand(opts *Options) *cobra.Command {
	var destroy app.DestroyOptions
	cmd := &cobra.Command{
		Use:   "destroy [path]",
		Short: "DESTRUCTIVE: stop and unregister an environment",
		Long:  "Stop and unregister an environment. Named data volumes are preserved unless --volumes is passed. Both forms require --yes, and this command never prompts.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			destroy.Target = targetArg(opts, args)
			result, err := a.Destroy(cmd.Context(), destroy)
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(result)
			}
			ui.Success("Destroyed environment %s", result.ProjectID)
			if result.Volumes {
				ui.Info("data volumes were deleted")
			} else {
				ui.Info("data volumes were preserved")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&destroy.Volumes, "volumes", false, "also delete named data volumes")
	cmd.Flags().BoolVar(&destroy.Yes, "yes", false, "confirm the destructive operation")
	return cmd
}
