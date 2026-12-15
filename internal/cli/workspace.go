package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/froeschke/serve/internal/app"
)

func newWorkspaceCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "workspace",
		Aliases: []string{"ws"},
		Short:   "Create and manage Git worktree workspaces",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newWorkspaceCreateCommand(opts),
		newWorkspaceListCommand(opts),
		newWorkspaceStatusCommand(opts),
		newWorkspacePathCommand(opts),
		newWorkspaceUpCommand(opts),
		newWorkspaceDownCommand(opts),
		newWorkspaceExecCommand(opts),
		newWorkspaceResumeCommand(opts),
		newWorkspaceRefreshCommand(opts),
		newWorkspaceRemoveCommand(opts),
	)
	return cmd
}

func newWorkspaceCreateCommand(opts *Options) *cobra.Command {
	var create app.WorkspaceCreateOptions
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a Git worktree with its own independent stack",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			create.Name = args[0]
			if create.Target == "." {
				create.Target = targetArg(opts, nil)
			}
			workspace, err := a.WorkspaceCreate(cmd.Context(), create)
			if workspace == nil || (err != nil && workspace.GroupID == "") {
				return err
			}
			if opts.JSON {
				if emitErr := ui.EmitJSON(workspace); emitErr != nil {
					return emitErr
				}
				return err
			}
			if workspace.GroupID != "" {
				ui.Success("Created group workspace %s in group %s", workspace.Name, workspace.GroupName)
				for _, member := range workspace.Members {
					ui.Info("member   %-20s %s", member.Name, member.Path)
					if member.URL != "" {
						ui.Info("  %s", member.URL)
					}
				}
				if create.NoStart {
					ui.Info("next     serve workspace up %s", workspace.Name)
				}
				return err
			}
			if err != nil {
				return err
			}
			ui.Success("Created workspace %s at %s", workspace.Name, workspace.Path)
			ui.Info("url      %s", workspace.URL)
			ui.Info("clone    %s", workspace.CloneStatus)
			if create.NoStart {
				ui.Info("next     serve workspace up %s", workspace.Name)
			} else {
				ui.Info("next     cd %s && serve up", workspace.Path)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&create.Target, "target", ".", "primary checkout to create the workspace from")
	cmd.Flags().StringVarP(&create.Branch, "branch", "b", "", "branch to check out (defaults to serve/<name>)")
	cmd.Flags().StringVar(&create.Base, "from", "", "base revision for a new branch")
	cmd.Flags().StringVar(&create.Path, "path", "", "absolute directory for the worktree")
	cmd.Flags().StringVar(&create.Source, "source", "", "registered environment to clone local data from")
	cmd.Flags().BoolVar(&create.Detach, "detach", false, "create a detached worktree at --from")
	cmd.Flags().BoolVar(&create.NoStart, "no-start", false, "create and register the worktree without starting it")
	cmd.Flags().BoolVar(&create.Empty, "empty", false, "start with empty local data instead of cloning the source")
	return cmd
}

func newWorkspaceListCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "list [path]",
		Short: "List workspaces for the current repository",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			workspaces, err := a.WorkspaceList(cmd.Context(), targetArg(opts, args))
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(workspaces)
			}
			for _, ws := range workspaces {
				role := "workspace"
				if ws.Primary {
					role = "primary"
				}
				ui.Printf("%-10s %-10s %-10s %s\n", ws.Name, role, ws.Status, ws.Path)
				if ws.GroupName != "" {
					ui.Printf("  group %s\n", ws.GroupName)
				}
				if ws.URL != "" {
					ui.Printf("  %s\n", ws.URL)
				}
			}
			return nil
		},
	}
}

func newWorkspaceStatusCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "status <name>",
		Short: "Show one workspace with its observed status",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			ws, err := a.WorkspaceStatus(cmd.Context(), targetArg(opts, nil), args[0])
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(ws)
			}
			ui.Printf("%s (%s)\n", ws.Name, ws.Status)
			ui.Printf("  path     %s\n", ws.Path)
			ui.Printf("  branch   %s\n", ws.Branch)
			ui.Printf("  url      %s\n", ws.URL)
			ui.Printf("  clone    %s\n", ws.CloneStatus)
			if ws.GroupName != "" {
				ui.Printf("  group    %s\n", ws.GroupName)
				for _, member := range ws.Members {
					ui.Printf("  member   %-20s %s\n", member.Name, member.Path)
				}
			}
			return nil
		},
	}
}

func newWorkspacePathCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "path <name>",
		Short: "Print a workspace's absolute path (suitable for scripts)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			path, err := a.WorkspacePath(cmd.Context(), targetArg(opts, nil), args[0])
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(map[string]string{"path": path})
			}
			fmt.Fprintln(cmd.OutOrStdout(), path)
			return nil
		},
	}
}

func newWorkspaceUpCommand(opts *Options) *cobra.Command {
	var up app.UpOptions
	cmd := &cobra.Command{
		Use:   "up <name>",
		Short: "Start one workspace",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			result, err := a.WorkspaceUp(cmd.Context(), targetArg(opts, nil), args[0], up)
			if handled, outErr := emitGroupOutcome(ui, opts, result, err); handled {
				return outErr
			}
			if err != nil {
				return err
			}
			ui.Success("%s is running", result.Domain)
			printURLs(ui, result.URLs)
			printDiagnostics(ui, result.Diagnostics)
			return nil
		},
	}
	cmd.Flags().BoolVar(&up.Build, "build", false, "rebuild the PHP image before starting")
	cmd.Flags().BoolVar(&up.AllowRemote, "allow-remote", false, "keep a non-local database instead of failing")
	return cmd
}

func newWorkspaceDownCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "down <name>",
		Short: "Stop one workspace while preserving data",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			c, err := a.WorkspaceDown(cmd.Context(), targetArg(opts, nil), args[0])
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(map[string]any{"projectId": c.Plan.ProjectID, "status": "stopped", "dataPreserved": true})
			}
			ui.Success("Stopped workspace %s (data preserved)", args[0])
			return nil
		},
	}
}

func newWorkspaceExecCommand(opts *Options) *cobra.Command {
	var service string
	var noTTY bool
	cmd := &cobra.Command{
		Use:   "exec <name> [--service name] -- <command>",
		Short: "Run a command inside one workspace",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			return a.WorkspaceExec(cmd.Context(), targetArg(opts, nil), args[0], service, args[1:], !noTTY)
		},
	}
	cmd.Flags().StringVar(&service, "service", "php", "service to execute in")
	cmd.Flags().BoolVar(&noTTY, "no-tty", false, "disable pseudo-terminal allocation")
	return cmd
}

func newWorkspaceResumeCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resume <name>",
		Short: "Retry a failed or pending workspace data clone",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			result, err := a.WorkspaceResume(cmd.Context(), targetArg(opts, nil), args[0], app.UpOptions{})
			if handled, outErr := emitGroupOutcome(ui, opts, result, err); handled {
				return outErr
			}
			if err != nil {
				return err
			}
			ui.Success("Resumed workspace %s", args[0])
			printURLs(ui, result.URLs)
			return nil
		},
	}
	return cmd
}

func newWorkspaceRefreshCommand(opts *Options) *cobra.Command {
	var refresh app.WorkspaceRefreshOptions
	cmd := &cobra.Command{
		Use:   "refresh <name>",
		Short: "Replace one workspace's local data from the clone source",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			refresh.Name = args[0]
			refresh.Target = targetArg(opts, nil)
			if err := a.WorkspaceRefresh(cmd.Context(), refresh); err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(map[string]any{"refreshed": refresh.Name})
			}
			ui.Success("Refreshed workspace %s", refresh.Name)
			return nil
		},
	}
	cmd.Flags().BoolVar(&refresh.Yes, "yes", false, "confirm replacing workspace data")
	return cmd
}

func newWorkspaceRemoveCommand(opts *Options) *cobra.Command {
	var remove app.WorkspaceRemoveOptions
	cmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Stop a workspace; keep its worktree and data by default",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			remove.Name = args[0]
			if remove.Target == "." {
				remove.Target = targetArg(opts, nil)
			}
			if err := a.WorkspaceRemove(cmd.Context(), remove); err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(map[string]any{
					"removed":         remove.Name,
					"worktreeDeleted": remove.DeleteWorktree,
					"dataPreserved":   !remove.Purge,
				})
			}
			ui.Success("Removed workspace %s from Serve", remove.Name)
			if remove.DeleteWorktree {
				ui.Info("worktree %s", "deleted")
			} else {
				ui.Info("worktree retained; pass --delete-worktree to delete it")
			}
			if !remove.Purge {
				ui.Info("data volumes were preserved; use --purge --yes to delete them")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remove.Target, "target", ".", "primary checkout that owns the workspace")
	cmd.Flags().BoolVar(&remove.Force, "force", false, "proceed when the worktree has uncommitted or ignored files")
	cmd.Flags().BoolVar(&remove.DeleteWorktree, "delete-worktree", false, "delete the Git worktree checkout")
	cmd.Flags().BoolVar(&remove.Purge, "purge", false, "delete the workspace's local data volumes")
	cmd.Flags().BoolVar(&remove.Yes, "yes", false, "confirm destructive actions")
	return cmd
}

func newSnapshotCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "snapshot",
		Short: "Save and restore local database snapshots",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "create [name]",
			Short: "Dump the managed database to Serve's snapshot directory",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				name := ""
				if len(args) > 0 {
					name = args[0]
				}
				snapshot, err := a.CreateSnapshot(cmd.Context(), targetArg(opts, nil), name)
				if err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(snapshot)
				}
				ui.Success("Created snapshot %s (%s)", snapshot.Name, humanSize(snapshot.Size))
				return nil
			},
		},
		&cobra.Command{
			Use:   "list",
			Short: "List database snapshots",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				snapshots, err := a.ListSnapshots(cmd.Context(), targetArg(opts, nil))
				if err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(snapshots)
				}
				if len(snapshots) == 0 {
					ui.Info("no snapshots yet")
					return nil
				}
				for _, snapshot := range snapshots {
					ui.Printf("%-24s %-10s %s\n", snapshot.Name, humanSize(snapshot.Size), snapshot.CreatedAt.Format("2006-01-02 15:04"))
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "restore <name>",
			Short: "Restore a database snapshot",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				if err := a.RestoreSnapshot(cmd.Context(), targetArg(opts, nil), args[0]); err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]string{"restored": args[0]})
				}
				ui.Success("Restored snapshot %s", args[0])
				return nil
			},
		},
		&cobra.Command{
			Use:   "delete <name>",
			Short: "Delete a database snapshot",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				a, ui, err := newApp(cmd, opts)
				if err != nil {
					return err
				}
				if err := a.DeleteSnapshot(cmd.Context(), targetArg(opts, nil), args[0]); err != nil {
					return err
				}
				if opts.JSON {
					return ui.EmitJSON(map[string]string{"deleted": args[0]})
				}
				ui.Success("Deleted snapshot %s", args[0])
				return nil
			},
		},
	)
	return cmd
}

func humanSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}
