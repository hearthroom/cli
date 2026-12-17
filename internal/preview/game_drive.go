package preview

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	cdpruntime "github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// GameShotSpec defines one viewport/theme capture.
type GameShotSpec struct {
	Name  string `json:"name"`
	Size  Size   `json:"size"`
	Theme string `json:"theme"`
}

// GameCanvasFact summarizes one <canvas> element mounted in the game stage.
type GameCanvasFact struct {
	Width        int `json:"width"`
	Height       int `json:"height"`
	ClientWidth  int `json:"clientWidth"`
	ClientHeight int `json:"clientHeight"`
}

// GameFacts are DOM/canvas observations read from the synthetic preview page.
type GameFacts struct {
	StageOpen          bool             `json:"stageOpen"`
	StageMode          string           `json:"stageMode"`
	StageWidth         int              `json:"stageWidth"`
	StageHeight        int              `json:"stageHeight"`
	StageChildren      int              `json:"stageChildren"`
	CanvasCount        int              `json:"canvasCount"`
	Canvases           []GameCanvasFact `json:"canvases"`
	HorizontalOverflow bool             `json:"horizontalOverflow"`
	BarrierShown       bool             `json:"barrierShown"`
	HistoryAvailable   bool             `json:"historyAvailable"`
	TextPreview        string           `json:"textPreview,omitempty"`
}

// GameShotResult records the screenshot, facts, and errors for one viewport.
type GameShotResult struct {
	Name           string    `json:"name"`
	Size           Size      `json:"size"`
	Theme          string    `json:"theme"`
	Shot           string    `json:"shot,omitempty"`
	Facts          GameFacts `json:"facts"`
	ConsoleErrors  []string  `json:"consoleErrors"`
	Warnings       []string  `json:"warnings"`
	FailedRequests []string  `json:"failedRequests"`
	Error          string    `json:"error,omitempty"`
}

// GamePreviewError is a flattened error entry across shots for quick consumption by Agents.
type GamePreviewError struct {
	Shot    string `json:"shot"`
	Kind    string `json:"kind"` // console | exception | network | drive
	Message string `json:"message"`
}

// GamePreviewReport is written to <outDir>/report.json and printed with --json.
type GamePreviewReport struct {
	Status     string             `json:"status"` // ok | error
	Card       string             `json:"card"`
	OutDir     string             `json:"outDir"`
	Locale     string             `json:"locale"`
	Mode       string             `json:"mode"`
	Shots      []GameShotResult   `json:"shots"`
	ErrorCount int                `json:"errorCount"`
	Errors     []GamePreviewError `json:"errors"`
}

// GameDriveOptions configures headless Chrome capture for game cards.
type GameDriveOptions struct {
	Chrome      string
	Origin      string
	Locale      string
	Mode        string
	Shots        []GameShotSpec
	OutDir       string
	ExpectCanvas bool
	SettleDelay  time.Duration
	Timeout      time.Duration
	Progress     func(string)
}

// ParseGameSizes parses a comma-separated WxH list; empty defaults to 390x844,1440x900.
func ParseGameSizes(spec string) ([]Size, error) {
	if strings.TrimSpace(spec) == "" {
		out := make([]Size, len(DefaultGameSizes))
		copy(out, DefaultGameSizes)
		return out, nil
	}
	return ParseSizes(spec)
}

// PlanGameShots builds the shot list from sizes and theme ("dark", "light", or "both").
func PlanGameShots(sizes []Size, theme string) ([]GameShotSpec, error) {
	var themes []string
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "", "dark":
		themes = []string{"dark"}
	case "light":
		themes = []string{"light"}
	case "both":
		themes = []string{"dark", "light"}
	default:
		return nil, fmt.Errorf("invalid --theme %q (use dark, light or both)", theme)
	}
	var out []GameShotSpec
	for _, sz := range sizes {
		for _, th := range themes {
			name := sz.Name
			if len(themes) > 1 {
				name = sz.Name + "-" + th
			}
			out = append(out, GameShotSpec{Name: name, Size: sz, Theme: th})
		}
	}
	return out, nil
}

func gameAllocator(ctx context.Context, chrome string) (context.Context, context.CancelFunc) {
	opts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	opts = append(opts,
		chromedp.ExecPath(chrome),
		chromedp.Flag("hide-scrollbars", true),
		chromedp.Flag("force-device-scale-factor", "1"),
		chromedp.Flag("use-angle", "swiftshader"),
		chromedp.Flag("enable-unsafe-swiftshader", true),
		chromedp.Flag("autoplay-policy", "no-user-gesture-required"),
	)
	return chromedp.NewExecAllocator(ctx, opts...)
}

// RunGamePreview drives headless Chrome across each GameShotSpec, writes PNG screenshots,
// collects console/exception/network errors, and returns all shot results.
func RunGamePreview(ctx context.Context, opts GameDriveOptions) ([]GameShotResult, error) {
	if opts.Timeout == 0 {
		opts.Timeout = 45 * time.Second
	}
	if opts.SettleDelay < 0 {
		opts.SettleDelay = 1200 * time.Millisecond
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, err
	}
	allocCtx, cancelAlloc := gameAllocator(ctx, opts.Chrome)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	defer cancelBrowser()
	if _, err := chromedp.Run(browserCtx, chromedp.Evaluate[int](`1`)); err != nil {
		return nil, fmt.Errorf("start %s: %w", opts.Chrome, err)
	}
	results := make([]GameShotResult, 0, len(opts.Shots))
	for _, spec := range opts.Shots {
		if opts.Progress != nil {
			opts.Progress(spec.Name)
		}
		results = append(results, driveGameShot(browserCtx, opts, spec))
	}
	return results, nil
}

func driveGameShot(browserCtx context.Context, opts GameDriveOptions, spec GameShotSpec) GameShotResult {
	res := GameShotResult{
		Name:           spec.Name,
		Size:           spec.Size,
		Theme:          spec.Theme,
		ConsoleErrors:  []string{},
		Warnings:       []string{},
		FailedRequests: []string{},
	}
	tabCtx, cancelTab := chromedp.NewContext(browserCtx)
	ctx, cancel := context.WithTimeout(tabCtx, opts.Timeout)

	var (
		mu             sync.Mutex
		wg             sync.WaitGroup
		consoleErrors  []string
		warnings       []string
		failedRequests []string
		reqURLs        = map[network.RequestID]string{}
	)
	finish := func() GameShotResult {
		cancel()
		cancelTab()
		wg.Wait()
		mu.Lock()
		res.ConsoleErrors = append([]string{}, consoleErrors...)
		res.Warnings = append([]string{}, warnings...)
		res.FailedRequests = append([]string{}, failedRequests...)
		mu.Unlock()
		return res
	}
	fail := func(step string, err error) GameShotResult {
		res.Error = step + ": " + err.Error()
		return finish()
	}
	if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		if _, err := cdp.Call(ctx, t, cdpruntime.Enable, cdp.Empty{}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, t, network.Enable, network.EnableParams{})
		return err
	})); err != nil {
		return fail("cdp enable", err)
	}

	exceptions := chromedp.Events(ctx, cdpruntime.ExceptionThrown)
	consoles := chromedp.Events(ctx, cdpruntime.ConsoleAPICalled)
	reqStarts := chromedp.Events(ctx, network.RequestWillBeSent)
	responses := chromedp.Events(ctx, network.ResponseReceived)
	loadFails := chromedp.Events(ctx, network.LoadingFailed)

	wg.Add(5)
	go func() {
		defer wg.Done()
		for ev, err := range exceptions {
			if err != nil {
				return
			}
			mu.Lock()
			consoleErrors = append(consoleErrors, "exception: "+exceptionText(ev))
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for ev, err := range consoles {
			if err != nil {
				return
			}
			if string(ev.Type) != "error" && string(ev.Type) != "warning" {
				continue
			}
			var parts []string
			for _, arg := range ev.Args {
				if arg == nil {
					continue
				}
				if arg.Value != nil {
					var s string
					if json.Unmarshal(arg.Value, &s) == nil {
						parts = append(parts, s)
					} else {
						parts = append(parts, string(arg.Value))
					}
				} else if arg.Description != "" {
					parts = append(parts, arg.Description)
				}
			}
			line := strings.TrimSpace(strings.Join(parts, " "))
			if line == "" {
				continue
			}
			mu.Lock()
			if string(ev.Type) == "error" {
				consoleErrors = append(consoleErrors, line)
			} else {
				warnings = append(warnings, line)
			}
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for ev, err := range reqStarts {
			if err != nil {
				return
			}
			if ev.Request != nil {
				mu.Lock()
				reqURLs[ev.RequestID] = ev.Request.URL
				mu.Unlock()
			}
		}
	}()
	go func() {
		defer wg.Done()
		for ev, err := range responses {
			if err != nil {
				return
			}
			if ev.Response == nil || ev.Response.Status < 400 {
				continue
			}
			if strings.HasSuffix(ev.Response.URL, "/favicon.ico") {
				continue
			}
			mu.Lock()
			failedRequests = append(failedRequests, fmt.Sprintf("HTTP %d %s", ev.Response.Status, ev.Response.URL))
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for ev, err := range loadFails {
			if err != nil {
				return
			}
			if ev.Canceled {
				continue
			}
			mu.Lock()
			u := reqURLs[ev.RequestID]
			if !strings.HasSuffix(u, "/favicon.ico") {
				msg := ev.ErrorText
				if u != "" {
					msg += " " + u
				}
				failedRequests = append(failedRequests, strings.TrimSpace(msg))
			}
			mu.Unlock()
		}
	}()

	q := url.Values{}
	if spec.Theme != "" {
		q.Set("theme", spec.Theme)
	}
	if opts.Locale != "" {
		q.Set("lang", opts.Locale)
	}
	if opts.Mode != "" {
		q.Set("mode", opts.Mode)
	}
	targetURL := opts.Origin + "/"
	if encoded := q.Encode(); encoded != "" {
		targetURL += "?" + encoded
	}

	var vpOpts []chromedp.EmulateViewportOption
	if spec.Size.W <= 500 {
		// Phone viewport: enable mobile + coarse touch emulation so virtual-input
		// and responsive phone layouts match a real phone.
		vpOpts = append(vpOpts, chromedp.EmulatePortrait, chromedp.EmulateMobile, chromedp.EmulateTouch)
	}
	if err := chromedp.Do(ctx,
		chromedp.EmulateViewport(int64(spec.Size.W), int64(spec.Size.H), vpOpts...),
		chromedp.Navigate(targetURL),
	); err != nil {
		return fail("navigate", err)
	}

	// Wait for the synthetic SDK + game boot (either stage mounted with content,
	// or history settled + initial script completed).
	readyExpr := `typeof window.__hrGamePreview === 'object' && window.__hrGamePreview.getFacts().historyAvailable && (window.__hrGamePreview.getFacts().stageChildren > 0 || window.__hrGamePreview.getFacts().barrierShown)`
	_ = waitFor(ctx, readyExpr, minDuration(opts.Timeout/2, 15*time.Second))

	// Wait for canvas mount on Phaser/Three/Godot cards so SwiftShader WebGL finishes booting.
	if opts.ExpectCanvas {
		canvasWait := minDuration(opts.Timeout/3, 10*time.Second)
		_ = waitFor(ctx, `typeof window.__hrGamePreview === 'object' && (window.__hrGamePreview.getFacts().canvasCount > 0 || window.__hrGamePreview.getFacts().barrierShown)`, canvasWait)
	}

	// Allow one settle window for WebGL/Phaser first frame and HUD layout.
	if opts.SettleDelay > 0 {
		select {
		case <-ctx.Done():
			return fail("settle", ctx.Err())
		case <-time.After(opts.SettleDelay):
		}
	}

	facts, err := chromedp.Run(ctx, chromedp.Evaluate[GameFacts](`window.__hrGamePreview.getFacts()`))
	if err != nil {
		return fail("facts", err)
	}
	res.Facts = facts

	png, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
	if err != nil {
		return fail("screenshot", err)
	}
	shotName := spec.Name + ".png"
	if err := os.WriteFile(filepath.Join(opts.OutDir, shotName), png, 0o644); err != nil {
		return fail("write screenshot", err)
	}
	res.Shot = shotName
	return finish()
}

// BuildGamePreviewReport aggregates shot results into a report with a flat error list.
func BuildGamePreviewReport(cardDir, outDir, locale, mode string, shots []GameShotResult) *GamePreviewReport {
	report := &GamePreviewReport{
		Status: "ok",
		Card:   cardDir,
		OutDir: outDir,
		Locale: locale,
		Mode:   mode,
		Shots:  shots,
		Errors: []GamePreviewError{},
	}
	for _, s := range shots {
		if s.Error != "" {
			report.Errors = append(report.Errors, GamePreviewError{Shot: s.Name, Kind: "drive", Message: s.Error})
		}
		for _, e := range s.ConsoleErrors {
			kind := "console"
			msg := e
			if strings.HasPrefix(e, "exception: ") {
				kind = "exception"
				msg = strings.TrimPrefix(e, "exception: ")
			}
			report.Errors = append(report.Errors, GamePreviewError{Shot: s.Name, Kind: kind, Message: msg})
		}
		for _, r := range s.FailedRequests {
			report.Errors = append(report.Errors, GamePreviewError{Shot: s.Name, Kind: "network", Message: r})
		}
	}
	report.ErrorCount = len(report.Errors)
	if report.ErrorCount > 0 {
		report.Status = "error"
	}
	return report
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
