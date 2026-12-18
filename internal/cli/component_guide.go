package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/component"
)

func (a *App) componentGuide() *cobra.Command {
	var list, offline bool
	var lang, cardDir, sourceDir string
	cmd := &cobra.Command{
		Use:   "guide [idea-or-component...]",
		Short: "Show which components to install, how to wire them, and live AGENTS.md examples",
		Long: `Returns a game recipe (which components to install, how they wire together)
plus each component's live AGENTS.md minimal example and rules, or prints one
component's AGENTS.md when given a component ID.

Examples:
  hearthroom component guide --list
  hearthroom component guide 海龜湯
  hearthroom component guide 狼人殺
  hearthroom component guide "打到怪要有震動"
  hearthroom component guide community/virtual-input
  hearthroom component guide official/game-core`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			query := strings.TrimSpace(strings.Join(args, " "))
			if list || query == "" {
				return a.printRecipeList(lang)
			}
			guide, err := a.componentCatalog().BuildGuide(cmd.Context(), query, component.GuideOptions{
				Lang:      lang,
				CardDir:   cardDir,
				SourceDir: sourceDir,
				Offline:   offline,
			})
			if err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(guide)
			}
			a.printGuideMarkdown(guide)
			return nil
		},
	}
	cmd.Flags().BoolVar(&list, "list", false, "list all canonical game recipes")
	cmd.Flags().StringVar(&lang, "lang", "", "language for recipe text (zh-Hant, en)")
	cmd.Flags().StringVar(&cardDir, "dir", "", "optional card folder to read installed AGENTS.md locally")
	cmd.Flags().StringVar(&sourceDir, "source-dir", "", "optional local components repository to read AGENTS.md offline")
	cmd.Flags().BoolVar(&offline, "offline", false, "skip catalog and GitHub network calls")
	return cmd
}

func (a *App) printRecipeList(lang string) error {
	cat, err := component.Recipes()
	if err != nil {
		return err
	}
	if a.Out.JSON {
		out := make([]component.RecipeMatch, 0, len(cat.Recipes))
		for _, r := range cat.Recipes {
			ids := make([]string, 0, len(r.Components))
			for _, c := range r.Components {
				ids = append(ids, c.ID)
			}
			out = append(out, component.RecipeMatch{
				ID: r.ID, Title: r.Title.Pick(lang), Wish: r.Wish.Pick(lang),
				Engine: r.Engine, GuideCmd: "hearthroom component guide " + r.ID, Components: ids,
			})
		}
		return a.Out.JSONValue(map[string]any{"recipes": out})
	}
	rows := make([][]string, 0, len(cat.Recipes))
	for _, r := range cat.Recipes {
		rows = append(rows, []string{r.ID, r.Engine, r.Title.Pick(lang)})
	}
	a.Out.Table([]string{"RECIPE", "ENGINE", "TITLE"}, rows)
	a.Out.Line("")
	a.Out.Line("Run \"hearthroom component guide <recipe-or-idea>\" to get install commands, wiring, and minimal examples.")
	return nil
}

func (a *App) printGuideMarkdown(g component.Guide) {
	if g.Recipe != nil {
		a.Out.Line("# %s (%s)", g.Recipe.Title, g.Recipe.ID)
		a.Out.Line("")
		a.Out.Line("> %s", g.Recipe.Wish)
		a.Out.Line("")
		a.Out.Line("- Engine: `%s`", g.Engine)
		if g.InitCmd != "" {
			a.Out.Line("- Scaffold: `%s`", g.InitCmd)
		}
		a.Out.Line("")
	} else if len(g.Ready) == 1 && g.Kind == "component" {
		c := g.Ready[0]
		a.Out.Line("# %s (`%s@%s`)", c.Title, c.ID, c.Version)
		a.Out.Line("")
		if c.Summary != "" {
			a.Out.Line("%s", c.Summary)
			a.Out.Line("")
		}
		if len(c.Keywords) > 0 {
			a.Out.Line("- Keywords: %s", strings.Join(c.Keywords, ", "))
		}
		if c.InstallCmd != "" {
			a.Out.Line("- Install: `%s`", c.InstallCmd)
		}
		a.Out.Line("")
	} else {
		a.Out.Line("# Component guide for %q", g.Query)
		a.Out.Line("")
	}

	if g.Kind != "component" {
		a.Out.Line("## Components to install")
		a.Out.Line("")
		if len(g.Ready) > 0 {
			a.Out.Line("### Ready now")
			for _, c := range g.Ready {
				opt := ""
				if c.Optional {
					opt = " (optional)"
				}
				desc := c.Role
				if desc == "" {
					desc = c.Summary
				}
				a.Out.Line("- `%s@%s`%s — %s", c.ID, c.Version, opt, desc)
				if c.InstallCmd != "" {
					a.Out.Line("  `%s`", c.InstallCmd)
				}
			}
			a.Out.Line("")
		}
		if len(g.Planned) > 0 {
			a.Out.Line("### Planned / not yet in catalog")
			for _, c := range g.Planned {
				a.Out.Line("- `%s` [planned] — %s", c.ID, c.Role)
			}
			a.Out.Line("")
		}
	}

	if g.Wiring != "" {
		a.Out.Line("## How to wire them together")
		a.Out.Line("")
		a.Out.Line("%s", g.Wiring)
		a.Out.Line("")
	}

	if len(g.Ready) > 0 {
		a.Out.Line("## Component guides & minimal examples (from AGENTS.md)")
		a.Out.Line("")
		for _, c := range g.Ready {
			header := c.ID
			if c.Version != "" {
				header += "@" + c.Version
			}
			a.Out.Line("### %s", header)
			if c.AgentGuideSource != "" {
				a.Out.Line("Source: `%s`", c.AgentGuideSource)
			}
			a.Out.Line("")
			if c.AgentGuide != "" {
				a.Out.Line("%s", c.AgentGuide)
			} else if c.AgentGuideError != "" {
				a.Out.Line("_(Could not load %s: %s)_", c.AgentGuidePath, c.AgentGuideError)
			}
			a.Out.Line("")
		}
	}

	if g.Kind != "component" {
		a.Out.Line("## Verify & publish")
		a.Out.Line("")
		a.Out.Line("`component add` / `update` / `remove` automatically update `assets/manifest.json` and cache locked component manifests under `.hearthroom/component-manifests/`. If `.hearthroom/` is missing (for example after cloning a repository), `game check` or `component restore` refills it from `hearthroom.lock.json` without manual hashing.")
		a.Out.Line("")
		a.Out.Line("1. `hearthroom game check my-game` (after editing your own files under `assets/`, run `hearthroom media manifest my-game` first or pass `--refresh-manifest` to `card push`)")
		a.Out.Line("2. `hearthroom game preview my-game` (offline phone + desktop screenshots with synthetic SDK)")
		a.Out.Line("3. `hearthroom game test my-game` (deterministic Node replay when using `assets/game/definition.mjs`)")
		a.Out.Line("4. `hearthroom card push my-game` (private trial card) or `hearthroom card push my-game --to <roleId> --validate` (update an existing owned card)")
		a.Out.Line("")
		a.Out.Line("### Updating an existing public card in place (`--to <roleId>`)")
		a.Out.Line("")
		a.Out.Line("- Use a new `media.folder` in `card.json` so updated files do not overwrite assets the published version is reading.")
		a.Out.Line("- Omitting `contexts/` keeps the existing card's contexts; set `\"contexts\": []` in `card.json` to clear them.")
		a.Out.Line("- Omitting `game.promoImages` keeps existing promo images; supply at least 1 image path to replace them.")
		a.Out.Line("- Finish with `hearthroom card rate my-game` (if rating changed), `hearthroom card push my-game --to <roleId> --validate`, and `hearthroom card submit my-game`.")
	}

	for _, w := range g.Warnings {
		a.Out.Note("%s", w)
	}
}
