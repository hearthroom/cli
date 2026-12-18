package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/component"
)

func init() {
	extraCommands = append(extraCommands, func(a *App) []*cobra.Command {
		return []*cobra.Command{a.componentCommand()}
	})
}

func (a *App) componentCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "component", Short: "Manage Hearthroom game components and sources"}
	cmd.AddCommand(a.componentPack(), a.componentSubmit(), a.componentSearch(), a.componentGuide(), a.componentShow(),
		a.componentInstall(false), a.componentInstall(true), a.componentRemove(), a.componentRestore(),
		a.componentSource(), a.componentInspect("ls"), a.componentInspect("verify"), a.componentInspect("lock"))
	return cmd
}

func (a *App) componentPack() *cobra.Command {
	var check, catalog bool
	var repo, target, base string
	cmd := &cobra.Command{
		Use:   "pack [source-dir]",
		Short: "Calculate component digests and generate the source index",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := dirArg(args)
			var join string
			if !check {
				if repo == "" {
					origin := exec.CommandContext(cmd.Context(), "git", "config", "--local", "--get", "remote.origin.url")
					origin.Dir = filepath.Clean(dir)
					output, err := origin.Output()
					if err != nil {
						return errors.New("pass --repo OWNER/REPO or configure a GitHub origin to generate the source link")
					}
					repo = strings.TrimSpace(string(output))
				}
				canonical, err := component.Repository(repo, a.Site)
				if err != nil {
					return err
				}
				join = strings.TrimRight(a.Site, "/") + "/games/components/sources/gh/" + canonical
			}
			result, err := component.Pack(dir, check, target)
			if err != nil {
				return err
			}
			if base != "" {
				if err := component.CheckPublishedVersions(cmd.Context(), dir, base); err != nil {
					return err
				}
			}
			if catalog {
				if err := a.componentCatalog().CheckDependencies(cmd.Context(), dir); err != nil {
					return err
				}
			}
			result.JoinURL = join
			if a.Out.JSON {
				return a.Out.JSONValue(result)
			}
			a.Out.Line("Checked %d component(s).", result.Components)
			for _, name := range result.Updated {
				a.Out.Line("Updated %s", name)
			}
			if join != "" {
				a.Out.Line("Join link: %s", join)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "check the existing digests and index without writing")
	cmd.Flags().StringVar(&repo, "repo", "", "GitHub repository for the join link (default: Git origin)")
	cmd.Flags().StringVar(&target, "target", "", "apply the official or community submission rules")
	cmd.Flags().BoolVar(&catalog, "catalog", false, "check curated dependencies against the platform catalog")
	cmd.Flags().StringVar(&base, "base", "", "check that published versions are unchanged from this full Git commit")
	return cmd
}

func componentTargetRepository(target string) (string, error) {
	switch target {
	case "official":
		return "hearthroom/components", nil
	case "community":
		return "hearthroom/components-community", nil
	default:
		return "", fmt.Errorf("use --to official or --to community (got %q)", target)
	}
}

func (a *App) componentSubmit() *cobra.Command {
	var target string
	cmd := &cobra.Command{
		Use:   "submit [component-dir]",
		Short: "Run the source checks and prepare a link to submit a pull request",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := componentTargetRepository(target)
			if err != nil {
				return err
			}
			dir, err := findSourceRoot(dirArg(args))
			if err != nil {
				return err
			}
			res, err := component.Pack(dir, false, target)
			if err != nil {
				return err
			}
			if _, err := component.Pack(dir, true, target); err != nil {
				return err
			}
			if err := a.componentCatalog().CheckDependencies(cmd.Context(), dir); err != nil {
				return err
			}
			pullRequest := "https://github.com/" + repo + "/compare?expand=1"
			guide := "https://github.com/" + repo + "/blob/main/CONTRIBUTING.md"
			if a.Out.JSON {
				return a.Out.JSONValue(map[string]any{"repository": repo, "pullRequest": pullRequest, "contributing": guide, "updated": res.Updated})
			}
			a.Out.Line("Checks passed for %d component(s).", res.Components)
			a.Out.Line("Follow %s and push your branch to your fork.", guide)
			a.Out.Line("Open a pull request at %s", pullRequest)
			return nil
		},
	}
	cmd.Flags().StringVar(&target, "to", "", "submission destination: community (new components and iterations) or official (core promotions)")
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

func findSourceRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		_, err := os.Lstat(filepath.Join(dir, component.SourceFile))
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s above %s; submit from a fork of the chosen source", component.SourceFile, start)
		}
		dir = parent
	}
}
