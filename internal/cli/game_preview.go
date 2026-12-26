package cli

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/output"
	"github.com/hearthroom/cli/internal/preview"
)

func (a *App) gamePreview() *cobra.Command {
	var (
		serve       bool
		open        bool
		checkFlag   bool
		port        int
		sizesSpec   string
		theme       string
		lang        string
		mode        string
		outDir      string
		repliesPath string
		waitDur     time.Duration
		timeoutDur  time.Duration
		players     int
	)
	cmd := &cobra.Command{
		Use:   "preview [dir]",
		Short: "Preview a full-page game card locally with a synthetic SDK, screenshots and console errors",
		Long: `Serves a full-page game card locally with a built-in synthetic Hearthroom SDK
(zero credits, offline, no push required), capturing phone (390x844) and desktop
(1440x900) screenshots plus console, uncaught exception and asset-request errors.

By default this command starts a temporary local server, drives headless Chrome
across the configured viewports, writes PNG screenshots and report.json under
<dir>/preview/game-shots/ (never uploaded by card push), prints the screenshot
paths and error list, and exits 1 if any console, exception or asset errors occurred.

Pass --serve to keep the local server running and print an interactive URL you
(or a browser-equipped agent) can open directly. All AI calls (sdk.context.run,
sdk.context.quote*, sdk.batch.*, sdk.message.send) return local mock responses
synthesized from card.json tools (or loaded from --replies / preview/game-replies.json).

Pass --players N (2..32) to enable the built-in local multiplayer room simulator
(implies --serve; cannot be combined with --check). Open the printed multiplayer
control page to launch player/spectator tabs or side-by-side panes, advance room
timers, toggle mock room AI states, and inspect per-player visibility.
Not simulated locally: credits and retry limits, rate and content rules, background
tabs, and card withdrawal — verify these with a private test card.

The synthetic SDK faithfully simulates the platform behaviors in sandbox-contract.json:
- archive.save/open/start/fork close the stage, emit stage:close then conversation:switch,
  and emit a revision-less reset followed by a revision-bearing reset on history.onChange
- concurrent archive writes reject immediately with BUSY and still count toward 10/min
- history.capabilities() starts unavailable (no_conversation) on load until initial reset
- sdk.channel keeps the shared event stream, and sdk.context.list shows what each seat
  reading it was sent`,
		Example: `  hearthroom game preview ./my-game
  hearthroom game preview ./my-game --sizes 390x844 --theme both
  hearthroom game preview ./my-game --serve --open
  hearthroom game preview ./my-game --players 4 --open
  hearthroom game preview ./my-game --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cardDir, err := filepath.Abs(dirArg(args))
			if err != nil {
				return output.Exit(2, err)
			}
			var replies map[string]any
			if repliesPath != "" {
				replies, err = preview.LoadGameReplies(repliesPath)
				if err != nil {
					return output.Exit(2, err)
				}
			}
			locale := strings.TrimSpace(lang)
			expectCanvas := false
			if raw, rerr := os.ReadFile(filepath.Join(cardDir, card.ManifestFile)); rerr == nil {
				var meta struct {
					Language string `json:"language"`
					Game     *struct {
						Engine string `json:"engine"`
					} `json:"game"`
				}
				if json.Unmarshal(raw, &meta) == nil {
					if locale == "" && meta.Language != "" {
						locale = meta.Language
					}
					if meta.Game != nil {
						switch strings.ToLower(meta.Game.Engine) {
						case "phaser", "three", "godot":
							expectCanvas = true
						}
					}
				}
			}
			if locale == "" {
				locale = "zh-Hant"
			}
			if mode == "" {
				mode = "normal"
			}
			serveTheme := theme
			if serveTheme == "" || serveTheme == "both" {
				serveTheme = "dark"
			}
			if players < 0 || players == 1 || players > 32 {
				return output.Exitf(2, "--players must be 0 (single-player) or 2..32 (got %d)", players)
			}
			if players > 0 && checkFlag {
				return output.Exitf(2, "--players cannot be combined with --check")
			}
			opts := preview.GameOptions{
				Locale:  locale,
				Theme:   serveTheme,
				Mode:    mode,
				Replies: replies,
				Players: players,
			}

			if (serve || open || players > 0) && !checkFlag {
				return preview.ServeGame(cardDir, port, opts, func(baseURL string) {
					q := url.Values{}
					q.Set("theme", serveTheme)
					q.Set("lang", locale)
					if mode != "normal" {
						q.Set("mode", mode)
					}
					fullURL := baseURL + "?" + q.Encode()
					var mpURL, gridURL string
					if players > 0 {
						mq := url.Values{}
						mq.Set("players", strings.TrimSpace(cmd.Flags().Lookup("players").Value.String()))
						mq.Set("cardKey", filepath.Base(cardDir))
						mq.Set("theme", serveTheme)
						mq.Set("lang", locale)
						if mode != "normal" {
							mq.Set("mode", mode)
						}
						mpURL = strings.TrimRight(baseURL, "/") + "/__hr_preview/multiplayer?" + mq.Encode()
						gridURL = mpURL + "&grid=1"
					}
					if a.Out.JSON {
						out := map[string]any{
							"url":    fullURL,
							"card":   cardDir,
							"locale": locale,
							"theme":  serveTheme,
							"mode":   mode,
						}
						if players > 0 {
							out["players"] = players
							out["multiplayerUrl"] = mpURL
							out["gridUrl"] = gridURL
						}
						_ = a.Out.JSONValue(out)
					} else if players > 0 {
						a.Out.Line("card:         %s", cardDir)
						a.Out.Line("multiplayer:  %s", mpURL)
						a.Out.Line("side-by-side: %s", gridURL)
						a.Out.Line("player 1:     %s&player=1&name=P1", fullURL)
						a.Out.Line("Ctrl-C stops the server.")
					} else {
						a.Out.Line("card:    %s", cardDir)
						a.Out.Line("preview: %s", fullURL)
						a.Out.Line("Ctrl-C stops the server.")
					}
					if open {
						if players > 0 {
							_ = openBrowser(mpURL)
						} else {
							_ = openBrowser(fullURL)
						}
					}
				})
			}

			chrome, err := preview.FindChrome()
			if err != nil {
				return output.Exitf(2, "%v; install Chrome, Chromium or Edge, set HEARTHROOM_CHROME to its executable, or use \"hearthroom game preview --serve\"", err)
			}
			sizes, err := preview.ParseGameSizes(sizesSpec)
			if err != nil {
				return output.Exit(2, err)
			}
			shots, err := preview.PlanGameShots(sizes, theme)
			if err != nil {
				return output.Exit(2, err)
			}
			shotsDir := outDir
			if shotsDir == "" {
				shotsDir = filepath.Join(cardDir, "preview", "game-shots")
			} else if absOut, aerr := filepath.Abs(shotsDir); aerr == nil {
				shotsDir = absOut
			}

			srv, err := preview.ListenGame(cardDir, port, opts)
			if err != nil {
				return output.Exit(2, err)
			}
			defer srv.Close()

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			results, err := preview.RunGamePreview(ctx, preview.GameDriveOptions{
				Chrome:       chrome,
				Origin:       srv.Origin,
				Locale:       locale,
				Mode:         mode,
				Shots:        shots,
				OutDir:       shotsDir,
				ExpectCanvas: expectCanvas,
				SettleDelay:  waitDur,
				Timeout:      timeoutDur,
				Progress: func(name string) {
					if !a.Out.JSON {
						a.Out.Note("capturing %s", name)
					}
				},
			})
			if err != nil {
				return output.Exit(2, err)
			}
			report := preview.BuildGamePreviewReport(cardDir, shotsDir, locale, mode, results)
			reportPath := filepath.Join(shotsDir, "report.json")
			if raw, merr := json.MarshalIndent(report, "", "  "); merr == nil {
				_ = os.WriteFile(reportPath, append(raw, '\n'), 0o644)
			}

			if a.Out.JSON {
				if err := a.Out.JSONValue(report); err != nil {
					return err
				}
			} else {
				a.Out.Line("card:    %s", cardDir)
				for _, s := range report.Shots {
					shotFile := "(none)"
					if s.Shot != "" {
						shotFile = filepath.Join(shotsDir, s.Shot)
					}
					errN := len(s.ConsoleErrors) + len(s.FailedRequests)
					if s.Error != "" {
						errN++
					}
					a.Out.Line("shot:    %s (%dx%d %s, stage=%s, canvas=%d, errors=%d)",
						shotFile, s.Size.W, s.Size.H, s.Theme, s.Facts.StageMode, s.Facts.CanvasCount, errN)
				}
				a.Out.Line("report:  %s", reportPath)
				for _, e := range report.Errors {
					a.Out.Line("✖ [%s] %s: %s", e.Shot, e.Kind, e.Message)
				}
				if report.ErrorCount == 0 {
					a.Out.Line("✔ 0 console/page errors")
				} else {
					a.Out.Line("✖ %d error(s)", report.ErrorCount)
				}
			}
			if report.ErrorCount > 0 {
				return output.ExitQuiet(1, "game preview found errors")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&serve, "serve", false, "keep the local synthetic preview server running and print its URL")
	cmd.Flags().BoolVar(&open, "open", false, "open the local preview URL in the default browser (implies --serve)")
	cmd.Flags().BoolVar(&checkFlag, "check", false, "capture headless Chrome screenshots and console errors, then exit (default)")
	cmd.Flags().IntVar(&port, "port", 0, "local TCP port (0 picks a free port)")
	cmd.Flags().StringVar(&sizesSpec, "sizes", "", "viewports as WxH,WxH (default 390x844,1440x900)")
	cmd.Flags().StringVar(&theme, "theme", "dark", "theme to preview: dark, light or both")
	cmd.Flags().StringVar(&lang, "lang", "", "player locale for sdk.user.get().locale (default from card.json or zh-Hant)")
	cmd.Flags().StringVar(&mode, "mode", "normal", "synthetic SDK mode: normal, no-contexts, paused-open, insufficient, limited-quote, limited-run")
	cmd.Flags().StringVar(&outDir, "out", "", "directory for screenshots and report.json (default <dir>/preview/game-shots)")
	cmd.Flags().StringVar(&repliesPath, "replies", "", "JSON file mapping context/tool names to local mock AI replies")
	cmd.Flags().DurationVar(&waitDur, "wait", 1200*time.Millisecond, "extra settle delay after mount before taking each screenshot")
	cmd.Flags().DurationVar(&timeoutDur, "timeout", 45*time.Second, "per-viewport timeout")
	cmd.Flags().IntVar(&players, "players", 0, "local multiplayer fake-room player count (2..32; implies --serve, 0 = single-player)")
	return cmd
}
