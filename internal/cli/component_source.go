package cli

import (
	"github.com/spf13/cobra"
)

func (a *App) componentSource() *cobra.Command {
	cmd := &cobra.Command{Use: "source", Short: "Manage component sources saved to your account"}
	cmd.AddCommand(
		&cobra.Command{
			Use: "add <repository-or-link>", Short: "Join a component source", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := a.RequireAuth(); err != nil {
					return err
				}
				item, err := a.componentCatalog().AddSource(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if a.Out.JSON {
					return a.Out.JSONValue(item)
				}
				a.Out.Line("Joined %s (%s/%s).", item.Name, item.Owner, item.Repo)
				return nil
			},
		},
		&cobra.Command{
			Use: "ls", Short: "List the other sources you joined", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if err := a.RequireAuth(); err != nil {
					return err
				}
				sources, err := a.componentCatalog().Sources(cmd.Context())
				if err != nil {
					return err
				}
				if a.Out.JSON {
					return a.Out.JSONValue(sources)
				}
				rows := make([][]string, 0, len(sources.Items))
				for _, item := range sources.Items {
					status := ""
					if item.Blocked() {
						status = "Blocked"
					}
					rows = append(rows, []string{item.Name, item.Owner + "/" + item.Repo, status})
				}
				a.Out.Table([]string{"NAME", "REPOSITORY", "STATUS"}, rows)
				return nil
			},
		},
		&cobra.Command{
			Use: "rm <repository-or-link>", Short: "Remove a source from your account", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if err := a.RequireAuth(); err != nil {
					return err
				}
				if err := a.componentCatalog().RemoveSource(cmd.Context(), args[0]); err != nil {
					return err
				}
				if a.Out.JSON {
					return a.Out.JSONValue(map[string]bool{"removed": true})
				}
				a.Out.Line("Removed %s from your account.", args[0])
				return nil
			},
		},
	)
	return cmd
}
