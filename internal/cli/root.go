package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/froeschke/serve/internal/app"
	"github.com/froeschke/serve/internal/version"
)

type Options struct {
	JSON    bool
	Quiet   bool
	Project string
}

func Execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return NewRootCommand(os.Stdout, os.Stderr).ExecuteContext(ctx)
}

func NewRootCommand(stdout, stderr io.Writer) *cobra.Command {
	opts := &Options{}
	root := &cobra.Command{
		Use:           "serve",
		Short:         "Local Laravel development environments with Docker and trusted HTTPS",
		Long:          "Serve runs Laravel applications in isolated Docker Compose stacks with a shared HTTPS proxy, databases, Redis, queues, Vite and Git worktree workspaces.",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	root.PersistentFlags().BoolVar(&opts.JSON, "json", false, "emit machine-readable JSON on stdout")
	root.PersistentFlags().BoolVarP(&opts.Quiet, "quiet", "q", false, "suppress progress output")
	root.PersistentFlags().StringVar(&opts.Project, "project", "", "target project path instead of the current directory")
	root.SetOut(stdout)
	root.SetErr(stderr)

	root.AddCommand(
		newSetupCommand(opts),
		newUpCommand(opts),
		newDownCommand(opts),
		newPoweroffCommand(opts),
		newRestartCommand(opts),
		newStatusCommand(opts),
		newPSCommand(opts),
		newDashboardCommand(opts),
		newLogsCommand(opts),
		newExecCommand(opts),
		newShellCommand(opts),
		newArtisanCommand(opts),
		newComposerCommand(opts),
		newNPMCommand(opts),
		newDBCommand(opts),
		newOpenCommand(opts),
		newTunnelCommand(opts),
		newPlanCommand(opts),
		newConfigCommand(opts),
		newDoctorCommand(opts),
		newProxyCommand(opts),
		newCertsCommand(opts),
		newWorkspaceCommand(opts),
		newGroupCommand(opts),
		newSnapshotCommand(opts),
		newDestroyCommand(opts),
		newVersionCommand(opts),
	)
	return root
}

func newApp(cmd *cobra.Command, opts *Options) (*app.App, *UI, error) {
	ui := &UI{Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr(), JSON: opts.JSON, Quiet: opts.Quiet}
	a, err := app.New(cmd.OutOrStdout(), cmd.ErrOrStderr(), ui)
	if err != nil {
		return nil, ui, err
	}
	return a, ui, nil
}

func targetArg(opts *Options, args []string) string {
	if opts != nil && opts.Project != "" {
		return opts.Project
	}
	if len(args) > 0 {
		return args[0]
	}
	return "."
}

func newVersionCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the Serve version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ui := &UI{Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr(), JSON: opts.JSON, Quiet: opts.Quiet}
			if opts.JSON {
				return ui.EmitJSON(map[string]string{"version": version.Version, "commit": version.Commit})
			}
			fmt.Fprintf(cmd.OutOrStdout(), "serve %s\n", version.Version)
			return nil
		},
	}
}
