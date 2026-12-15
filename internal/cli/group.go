package cli

import (
	"github.com/spf13/cobra"

	"github.com/froeschke/serve/internal/app"
)

func newGroupCommand(opts *Options) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "group",
		Aliases: []string{"groups"},
		Short:   "Manage local-only project groups",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(
		newGroupCreateCommand(opts),
		newGroupAddCommand(opts),
		newGroupRemoveCommand(opts),
		newGroupListCommand(opts),
		newGroupShowCommand(opts),
		newGroupDeleteCommand(opts),
	)
	return cmd
}

func newGroupCreateCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "create <name> <project> <project>...",
		Short: "Create a local group of projects",
		Args:  cobra.MinimumNArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			group, err := a.GroupCreate(cmd.Context(), args[0], args[1:])
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(group)
			}
			ui.Success("Created group %s", group.Name)
			printGroup(ui, group)
			return nil
		},
	}
}

func newGroupAddCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "add <name> <project>...",
		Short: "Add one or more projects to a group",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			group, err := a.GroupAdd(cmd.Context(), args[0], args[1:])
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(group)
			}
			ui.Success("Updated group %s", group.Name)
			printGroup(ui, group)
			return nil
		},
	}
}

func newGroupRemoveCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <name> <project>...",
		Short: "Remove projects from a group without touching their files or data",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			group, err := a.GroupRemove(cmd.Context(), args[0], args[1:])
			if err != nil {
				return err
			}
			if opts.JSON {
				if group == nil {
					return ui.EmitJSON(map[string]any{"group": args[0], "deleted": true})
				}
				return ui.EmitJSON(group)
			}
			if group == nil {
				ui.Success("Removed %s; the empty group was deleted", args[0])
				return nil
			}
			ui.Success("Updated group %s", group.Name)
			printGroup(ui, group)
			return nil
		},
	}
}

func newGroupListCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List local project groups",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			groups, err := a.GroupList(cmd.Context())
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(groups)
			}
			if len(groups) == 0 {
				ui.Info("no groups yet")
				return nil
			}
			for _, group := range groups {
				ui.Printf("%-16s %d project(s), %d workspace(s)\n", group.Name, len(group.Members), len(group.Workspaces))
				for _, member := range group.Members {
					ui.Printf("  %-24s %s\n", member.Name, member.Root)
				}
			}
			return nil
		},
	}
}

func newGroupShowCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Show a group, its member projects and group workspaces",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			group, err := a.GroupShow(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(group)
			}
			ui.Printf("%s (%s)\n", group.Name, group.ID)
			printGroup(ui, group)
			return nil
		},
	}
}

func newGroupDeleteCommand(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a group; leaves projects, worktrees and data untouched",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, ui, err := newApp(cmd, opts)
			if err != nil {
				return err
			}
			if err := a.GroupDelete(cmd.Context(), args[0]); err != nil {
				return err
			}
			if opts.JSON {
				return ui.EmitJSON(map[string]string{"deleted": args[0]})
			}
			ui.Success("Deleted group %s", args[0])
			return nil
		},
	}
}

func printGroup(ui *UI, group *app.Group) {
	for _, member := range group.Members {
		ui.Info("member   %-20s %s", member.Name, member.Root)
	}
	for _, workspace := range group.Workspaces {
		ui.Info("workspace %-19s %d project(s)", workspace.Name, len(workspace.Members))
	}
}
