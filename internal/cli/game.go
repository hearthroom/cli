package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/media"
	"github.com/hearthroom/cli/internal/output"
)

func init() {
	extraCommands = append(extraCommands, func(a *App) []*cobra.Command {
		return []*cobra.Command{a.gameCommand()}
	})
}

func (a *App) gameCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "game", Short: "Create, check, test and preview Hearthroom game cards"}
	cmd.AddCommand(a.gameInit(), a.gameTest(), a.gameCompare(), a.gamePreview())
	var offline bool
	var sourceDir string
	checkCmd := &cobra.Command{
		Use:   "check [dir]",
		Short: "Check a game's declaration, installed component files and promotion images",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			folder, err := loadFolder(args)
			if err != nil {
				return err
			}
			if (!offline || sourceDir != "") && folder.Rules != nil && folder.Rules.PageMode == "sandbox" {
				if _, statErr := os.Lstat(filepath.Join(folder.Dir, component.LockFile)); statErr == nil {
					if lock, lerr := component.LoadLock(folder.Dir); lerr == nil && len(lock.Components) > 0 && component.VerifyLock(folder.Dir, lock) == nil {
						needsCache := false
						for _, item := range lock.Components {
							if _, merr := component.ReadInstalledManifest(folder.Dir, item); errors.Is(merr, fs.ErrNotExist) {
								needsCache = true
								break
							}
						}
						if needsCache {
							_ = component.WithLock(folder.Dir, func() error {
								locked, lerr := component.LoadLock(folder.Dir)
								if lerr != nil || len(locked.Components) == 0 || component.VerifyLock(folder.Dir, locked) != nil {
									return lerr
								}
								hydrateCtx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
								defer cancel()
								_, err := a.componentCatalog().EnsureManifestCaches(hydrateCtx, folder.Dir, locked, component.RestoreOptions{
									SourceDir: sourceDir,
									Offline:   offline,
								})
								return err
							})
						}
					}
				}
			}
			meta, findings := game.Check(folder, true)
			var report string
			if len(findings) == 0 && len(meta.Inventory)+len(meta.Promos) > 0 {
				var caps *media.Capabilities
				if !offline && a.RequireAuth() == nil {
					current, e := media.Probe(cmd.Context(), a.Client())
					if e != nil {
						return e
					}
					caps = &current
				}
				report, _, err = game.Plan(cmd.Context(), a.Client(), folder, meta, false, caps)
				if err != nil {
					findings = append(findings, game.Finding{Path: game.AssetFile, Code: "GAME_ASSET_PREFLIGHT", Message: err.Error()})
				}
			}
			if !offline && len(findings) == 0 && meta.Hosting != nil && meta.Hosting.GitHub != nil {
				_, err = game.ResolveHosting(cmd.Context(), a.componentCatalog().GitHub, meta)
				if err != nil {
					findings = append(findings, game.Finding{Path: "card.json/hosting/github", Code: "GAME_GITHUB_ASSET", Message: err.Error()})
				}
			}
			if a.Out.JSON {
				if err := a.Out.JSONValue(struct {
					OK       bool           `json:"ok"`
					Findings []game.Finding `json:"findings"`
					Report   string         `json:"assetPreflight,omitempty"`
				}{len(findings) == 0, findings, report}); err != nil {
					return err
				}
			} else {
				for _, f := range findings {
					a.Out.Line("%s", f.Error())
				}
				if len(findings) == 0 {
					if report != "" {
						a.Out.Line("%s", report)
					}
					a.Out.Line("Game checks passed.")
				}
			}
			if len(findings) > 0 {
				return output.ExitQuiet(1, "game checks failed")
			}
			return nil
		},
	}
	checkCmd.Flags().BoolVar(&offline, "offline", false, "skip GitHub asset verification and automatic manifest cache restoration")
	checkCmd.Flags().StringVar(&sourceDir, "source-dir", "", "optional local component source repository for restoring missing cached component manifests")
	cmd.AddCommand(checkCmd)
	return cmd
}

func (a *App) gameInit() *cobra.Command {
	var opts game.StarterOptions
	var method, repo, ref, root string
	cmd := &cobra.Command{
		Use:   "init <dir>",
		Short: "Create a playable starter game card with pinned components and game tags",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.Hosting = component.Hosting{Assets: method}
			switch method {
			case "library":
			case "github":
				canonical, err := component.Repository(repo, "")
				if err != nil {
					return err
				}
				opts.Hosting.GitHub = &component.GitHubHosting{Repo: canonical, Ref: ref, Root: root}
			default:
				return output.Exitf(2, "--hosting must be library or github")
			}
			if err := game.Init(cmd.Context(), a.componentCatalog(), args[0], opts); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(map[string]any{"dir": args[0], "engine": opts.Engine, "hosting": method, "gameTags": []int{19}})
			}
			a.Out.Line("Created %s. Edit card.json and run hearthroom game check.", args[0])
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.Engine, "engine", "dom", "game engine: dom, phaser, three or godot")
	cmd.Flags().StringVar(&opts.Template, "template", "counter", "starter template")
	cmd.Flags().StringVar(&opts.Language, "language", "en", "card content language")
	cmd.Flags().StringVar(&method, "hosting", "library", "asset hosting: library or github")
	cmd.Flags().StringVar(&repo, "repo", "", "GitHub repository for GitHub hosting")
	cmd.Flags().StringVar(&ref, "ref", "main", "GitHub ref to pin on push")
	cmd.Flags().StringVar(&root, "root", "assets", "assets directory within the GitHub repository")
	return cmd
}

func (a *App) gameTest() *cobra.Command {
	var log, replies, trace string
	var values []string
	cmd := &cobra.Command{
		Use:   "test [dir]",
		Short: "Replay commands and recorded tool calls in Node.js and print the state hash",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := game.ReplayWithTrace(cmd.Context(), dirArg(args), log, replies, trace, values)
			if err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(result)
			}
			a.Out.Line("%s (%d commands, %d bytes of state)", result.Hash, result.Turns, result.StateBytes)
			return nil
		},
	}
	cmd.Flags().StringVar(&log, "log", "", "JSON command array or object with seed and commands")
	cmd.Flags().StringVar(&trace, "trace", "", "Write a new local comparison file with command names, event names and changed paths")
	cmd.Flags().StringArrayVar(&values, "trace-value", nil, "Also record a public numeric state field, e.g. /stats/score (repeatable)")
	cmd.Flags().StringVar(&replies, "replies", "", "JSON array of recorded valid tool calls")
	return cmd
}

func (a *App) gameCompare() *cobra.Command {
	return &cobra.Command{
		Use:     "compare before.json after.json",
		Short:   "Find the first difference between two local traces without running a card",
		Example: "  hearthroom game test my-game --log moves.json --trace before.json\n  # Edit the rules, then run the same log again.\n  hearthroom game test my-game --log moves.json --trace after.json\n  hearthroom game compare before.json after.json --json",
		Args:    cobra.ExactArgs(2),
		// Bypass root setup, including config access and the update check.
		PersistentPreRunE: func(*cobra.Command, []string) error { a.Out.JSON = a.jsonOut; return nil },
		RunE: func(_ *cobra.Command, args []string) error {
			c, err := game.Compare(args[0], args[1])
			if err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(c)
			}
			a.Out.Line("%s", c.Summary)
			for _, line := range c.Details() {
				a.Out.Line("%s", line)
			}
			return nil
		},
	}
}
