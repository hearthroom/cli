package cli

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/output"
)

func (a *App) componentCatalog() component.Catalog {
	client := a.Client()
	return component.Catalog{Site: client, GitHub: component.GitHub{HTTP: client.HTTP}}
}

func (a *App) componentSearch() *cobra.Command {
	var kind, engine, source string
	var limit, offset int
	cmd := &cobra.Command{
		Use:   "search [query]",
		Short: "Search the component catalog by text, kind, engine, or source",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
			for key, value := range map[string]string{"kind": kind, "engine": engine, "source": source} {
				if value != "" {
					q.Set(key, value)
				}
			}
			if len(args) != 0 {
				q.Set("q", args[0])
			}
			page, err := a.componentCatalog().Search(cmd.Context(), q)
			if err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(page)
			}
			var rows [][]string
			for _, item := range page.Items {
				rows = append(rows, []string{item.ID, item.Version, item.Title})
			}
			a.Out.Table([]string{"ID", "VERSION", "TITLE"}, rows)
			for _, warning := range page.Warnings {
				a.Out.Note("%s", warning)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "", "component kind")
	cmd.Flags().StringVar(&engine, "engine", "", "game engine")
	cmd.Flags().StringVar(&source, "source", "", "component source name")
	cmd.Flags().IntVar(&limit, "limit", 24, "number of entries to return")
	cmd.Flags().IntVar(&offset, "offset", 0, "number of entries to skip")
	return cmd
}

func (a *App) componentShow() *cobra.Command {
	var lang string
	cmd := &cobra.Command{
		Use:   "show <id[@version]>",
		Short: "Show a published component manifest and its pinned source",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, version, err := component.ParseReference(args[0])
			if err != nil {
				return output.Exit(2, err)
			}
			catalog := a.componentCatalog()
			catalog.Lang = lang
			if !component.Curated(id) && version == "" {
				entry, err := catalog.ShowPersonal(cmd.Context(), id)
				if err != nil {
					return err
				}
				return a.Out.JSONValue(entry)
			}
			var entry component.CatalogDetail
			if component.Curated(id) {
				entry, err = catalog.Lookup(cmd.Context(), id, version, nil)
			} else {
				entry, err = catalog.LookupPersonal(cmd.Context(), id, version, nil, nil)
			}
			if err != nil {
				return err
			}
			return a.Out.JSONValue(entry)
		},
	}
	cmd.Flags().StringVar(&lang, "lang", "", "language for the title, summary and README (zh-Hant, zh-Hans, en, ja, ko)")
	return cmd
}

func (a *App) componentInstall(update bool) *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "add <id[@version]>",
		Short: "Install a published component at a pinned version",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := loadFolder([]string{dir})
			if err != nil {
				return err
			}
			var next component.Lock
			err = component.WithLock(f.Dir, func() error {
				old, err := component.LoadLock(f.Dir)
				if err != nil {
					return err
				}
				if err := component.VerifyLock(f.Dir, old); err != nil {
					return err
				}
				if update && len(args) == 0 {
					for _, item := range old.Components {
						args = append(args, item.ID)
					}
					if len(args) == 0 {
						next = old
						return nil
					}
				}
				nextLock, packages, err := a.componentCatalog().Plan(cmd.Context(), old, args, update)
				if err != nil {
					return err
				}
				if err := component.InstallWithTemplates(f.Dir, nextLock, packages, !update); err != nil {
					return err
				}
				next = nextLock
				return nil
			})
			if err != nil {
				return err
			}
			return a.printInstalled(next)
		},
	}
	if update {
		cmd.Use = "update [id]"
		cmd.Short = "Update locked components from their original source repositories"
		cmd.Args = cobra.MaximumNArgs(1)
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "card folder")
	return cmd
}

func (a *App) printInstalled(lock component.Lock) error {
	if a.Out.JSON {
		return a.Out.JSONValue(lock)
	}
	if len(lock.Components) == 0 {
		a.Out.Line("No components installed.")
		return nil
	}
	rows := make([][]string, 0, len(lock.Components))
	for _, item := range lock.Components {
		rows = append(rows, []string{item.ID, item.Version, item.Source, item.Commit})
	}
	a.Out.Table([]string{"ID", "VERSION", "SOURCE", "COMMIT"}, rows)
	return nil
}

func (a *App) componentInspect(action string) *cobra.Command {
	cmd := &cobra.Command{
		Use:  action + " [dir]",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := dirArg(args)
			lock, err := component.LoadLock(dir)
			if err != nil {
				return err
			}
			if action != "ls" {
				if err := component.VerifyLock(dir, lock); err != nil {
					return err
				}
			}
			if action == "lock" {
				return a.Out.JSONValue(lock)
			}
			if action == "verify" && !a.Out.JSON {
				a.Out.Line("Verified %d installed component(s).", len(lock.Components))
				return nil
			}
			return a.printInstalled(lock)
		},
	}
	cmd.Short = map[string]string{"verify": "Verify installed files against the lock without a network call",
		"ls": "List the components recorded in the card lock", "lock": "Print the verified card lock"}[action]
	return cmd
}

func (a *App) componentRemove() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "remove <id>",
		Short: "Remove a component from the lock and remove its verified installed files",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := loadFolder([]string{dir})
			if err != nil {
				return err
			}
			id, version, err := component.ParseReference(args[0])
			if err != nil {
				return err
			}
			if version != "" {
				return fmt.Errorf("remove expects a component ID without a version")
			}
			var result component.Lock
			if err := component.WithLock(f.Dir, func() error {
				result, err = component.Remove(f.Dir, id)
				return err
			}); err != nil {
				return err
			}
			return a.printInstalled(result)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "card folder")
	return cmd
}
