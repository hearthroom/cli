package preview

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/gamecontract"
	"github.com/hearthroom/cli/internal/media"
)

//go:embed assets/game-sdk.js
var gameSDKJS []byte

// DefaultGameSizes are the phone and desktop viewports required for game card preview.
var DefaultGameSizes = []Size{
	{Name: "phone", W: 390, H: 844},
	{Name: "desktop", W: 1440, H: 900},
}

const (
	gameManifestStart = "/*hr:manifest*/"
	gameManifestEnd   = "/*/hr:manifest*/"
)

// GameOptions configures the local synthetic game preview server.
type GameOptions struct {
	Locale             string         // default from card.json language or zh-Hant
	Theme              string         // dark | light (default dark)
	Mode               string         // normal | no-contexts | ...
	Replies            map[string]any // optional fake AI responses keyed by context:tool, tool, context or "*"
	HistoryReadyMs     int            // initial history.capabilities unavailable window (default 30ms; <0 uses default)
	ArchiveDelayMs     int            // simulated archive action duration for concurrency/BUSY checks (default 10ms)
	SwitchResetDelayMs int            // delay between revision-less and revision-bearing history resets (default 20ms)
	Players            int            // 0 = single-player unchanged; >=2 enables local multiplayer fake-room preview
}

// GameServer is a running local synthetic game preview HTTP server.
type GameServer struct {
	URL    string
	Origin string
	ln     net.Listener
	srv    *http.Server
}

// Close stops the game preview server.
func (s *GameServer) Close() error { return s.srv.Close() }

// ListenGame starts the local synthetic game preview server on 127.0.0.1:port (0 picks a free port).
func ListenGame(cardDir string, port int, opts GameOptions) (*GameServer, error) {
	s, err := newGameServer(cardDir, port, opts)
	if err != nil {
		return nil, err
	}
	go func() { _ = s.srv.Serve(s.ln) }()
	return s, nil
}

// ServeGame listens on 127.0.0.1:port until the process exits.
func ServeGame(cardDir string, port int, opts GameOptions, ready func(url string)) error {
	s, err := newGameServer(cardDir, port, opts)
	if err != nil {
		return err
	}
	if ready != nil {
		ready(s.URL)
	}
	return s.srv.Serve(s.ln)
}

func newGameServer(cardDir string, port int, opts GameOptions) (*GameServer, error) {
	absDir, err := filepath.Abs(cardDir)
	if err != nil {
		return nil, err
	}
	// Validate card launch rules eagerly so callers get an immediate error before opening Chrome.
	if _, err := RenderGamePreviewHTML(absDir, opts); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().(*net.TCPAddr)
	origin := fmt.Sprintf("http://127.0.0.1:%d", addr.Port)
	return &GameServer{
		Origin: origin,
		URL:    origin + "/",
		ln:     ln,
		srv: &http.Server{
			Handler:           GameHandler(absDir, opts),
			ReadHeaderTimeout: 10 * time.Second,
		},
	}, nil
}

// GameHandler serves the synthetic game preview page, the embedded synthetic SDK,
// and the card's local assets under /gh/ (and /assets/) with proper MIME types and CORS.
func GameHandler(cardDir string, opts GameOptions) http.Handler {
	mux := http.NewServeMux()
	noStore := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			h.ServeHTTP(w, r)
		})
	}
	mux.HandleFunc("/__hr_preview/game-sdk.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(gameSDKJS)
	})
	if opts.Players > 0 {
		registerMultiplayerRoutes(mux)
	}
	assetHandler := noStore(gameAssetsHandler(filepath.Join(cardDir, "assets")))
	mux.Handle("/gh/", http.StripPrefix("/gh/", assetHandler))
	mux.Handle("/assets/", http.StripPrefix("/assets/", assetHandler))
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		reqOpts := opts
		q := r.URL.Query()
		if v := strings.TrimSpace(q.Get("theme")); v == "dark" || v == "light" {
			reqOpts.Theme = v
		}
		if v := strings.TrimSpace(q.Get("lang")); v != "" {
			reqOpts.Locale = v
		} else if v := strings.TrimSpace(q.Get("locale")); v != "" {
			reqOpts.Locale = v
		}
		if v := strings.TrimSpace(q.Get("mode")); v != "" {
			reqOpts.Mode = v
		}
		doc, err := RenderGamePreviewHTML(cardDir, reqOpts)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, doc)
	})
	return mux
}

var (
	ruleBlockTokenRe = regexp.MustCompile(`(?ims)(?:^[ \t]*` + "```" + `[^\n]*\n[\s\S]*?^[ \t]*` + "```" + `[ \t]*$)|(<style\b[^>]*>[\s\S]*?</style\s*>)|(<script\b([^>]*)>([\s\S]*?)</script\s*>)`)
	scriptSrcRelRe   = regexp.MustCompile(`(?i)\bsrc\s*=\s*(["'])assets/([^"']+)["']`)
)

// RenderGamePreviewHTML reads the card folder and produces a self-contained local HTML
// page with the sandbox theme variables, synthetic SDK, and the card's game launch scripts.
func RenderGamePreviewHTML(cardDir string, opts GameOptions) (string, error) {
	rulesPath := filepath.Join(cardDir, card.RulesFile)
	rulesRaw, err := os.ReadFile(rulesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%s has no %s; pass a built Hearthroom game card folder (e.g. from hearthroom game init or build-demo-card)", cardDir, card.RulesFile)
		}
		return "", fmt.Errorf("read %s: %w", rulesPath, err)
	}
	var rulesDoc struct {
		Rules []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Replace string `json:"replace"`
			Enabled *bool  `json:"enabled"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(rulesRaw, &rulesDoc); err != nil {
		return "", fmt.Errorf("parse %s: %w", rulesPath, err)
	}

	// Read optional card.json metadata (name, language, tools).
	cardName := filepath.Base(cardDir)
	locale := strings.TrimSpace(opts.Locale)
	toolSchemas := map[string]any{}
	if raw, err := os.ReadFile(filepath.Join(cardDir, card.ManifestFile)); err == nil {
		var meta struct {
			Name     string `json:"name"`
			Language string `json:"language"`
			Tools    []struct {
				Name   string `json:"name"`
				Schema any    `json:"schema"`
			} `json:"tools"`
		}
		if json.Unmarshal(raw, &meta) == nil {
			if meta.Name != "" {
				cardName = meta.Name
			}
			if locale == "" && meta.Language != "" {
				locale = meta.Language
			}
			for _, tool := range meta.Tools {
				if tool.Name != "" && tool.Schema != nil {
					toolSchemas[tool.Name] = tool.Schema
				}
			}
		}
	}
	if locale == "" {
		locale = "zh-Hant"
	}
	theme := opts.Theme
	if theme != "light" {
		theme = "dark"
	}
	mode := opts.Mode
	if mode == "" {
		mode = "normal"
	}

	// Load optional initial variables.json.
	var varsData any
	if raw, err := os.ReadFile(filepath.Join(cardDir, card.VariablesFile)); err == nil {
		var vf struct {
			Data any `json:"data"`
		}
		if json.Unmarshal(raw, &vf) == nil && vf.Data != nil {
			varsData = vf.Data
		}
	}

	// Load optional default preview/game-replies.json if caller did not pass custom replies.
	replies := opts.Replies
	if replies == nil {
		if loaded, err := LoadGameReplies(filepath.Join(cardDir, "preview", "game-replies.json")); err == nil {
			replies = loaded
		}
	}

	// Optional sample author DLC for sdk.workshop.dlc; the synthetic SDK has its own defaults.
	var dlc []map[string]any
	dlcFile := filepath.Join(cardDir, "preview", "game-dlc.json")
	if raw, err := os.ReadFile(dlcFile); err == nil {
		if err := json.Unmarshal(raw, &dlc); err != nil {
			return "", fmt.Errorf("parse %s: %w", dlcFile, err)
		}
	}

	// Build local /gh/ asset manifest so game-core's assetApi accepts every local file.
	localManifest, err := buildLocalPreviewManifest(cardDir)
	if err != nil {
		return "", err
	}

	channels, err := channelHistories(cardDir)
	if err != nil {
		return "", err
	}

	// Extract <style> and <script> blocks from enabled rules (in rule order).
	var styles []string
	if cssBytes, err := os.ReadFile(filepath.Join(cardDir, card.CardCSSFile)); err == nil && len(cssBytes) > 0 {
		styles = append(styles, "<style>"+escapeClosingTag(string(cssBytes), "style")+"</style>")
	}
	var scripts []string
	for _, r := range rulesDoc.Rules {
		if r.Enabled != nil && !*r.Enabled {
			continue
		}
		for _, m := range ruleBlockTokenRe.FindAllStringSubmatch(r.Replace, -1) {
			if m[1] != "" {
				styles = append(styles, m[1])
				continue
			}
			if m[2] != "" {
				attrs := scriptSrcRelRe.ReplaceAllString(m[3], `src=$1/gh/$2$1`)
				body := rewriteLaunchManifest(m[4], localManifest)
				scripts = append(scripts, "<script"+attrs+">"+body+"</script>")
			}
		}
	}
	if len(scripts) == 0 {
		return "", fmt.Errorf("%s has no enabled <script> launch rule to preview", rulesPath)
	}

	// Optional welcome text shown behind the full-page stage (when stage is closed).
	welcomeText := "Local synthetic game preview · 0 credits"
	if raw, err := os.ReadFile(filepath.Join(cardDir, card.WelcomeFile)); err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed != "" && trimmed != "⟦hearthroom-game-launch⟧" {
			welcomeText = trimmed
		}
	}

	historyReadyMs := opts.HistoryReadyMs
	if historyReadyMs == 0 {
		historyReadyMs = 30
	} else if historyReadyMs < 0 {
		historyReadyMs = 0
	}
	archiveDelayMs := opts.ArchiveDelayMs
	if archiveDelayMs == 0 {
		archiveDelayMs = 10
	} else if archiveDelayMs < 0 {
		archiveDelayMs = 0
	}
	switchResetDelayMs := opts.SwitchResetDelayMs
	if switchResetDelayMs == 0 {
		switchResetDelayMs = 20
	} else if switchResetDelayMs < 0 {
		switchResetDelayMs = 0
	}

	cfg := map[string]any{
		"cardKey":            filepath.Base(cardDir),
		"cardName":           cardName,
		"locale":             locale,
		"theme":              theme,
		"mode":               mode,
		"toolSchemas":        toolSchemas,
		"replies":            replies,
		"channelHistories":   channels,
		"dlc":                dlc,
		"variables":          varsData,
		"historyReadyMs":     historyReadyMs,
		"archiveDelayMs":     archiveDelayMs,
		"switchResetDelayMs": switchResetDelayMs,
	}
	if opts.Players > 0 {
		cfg["multiplayer"] = map[string]any{
			"players":   opts.Players,
			"workerUrl": "/__hr_preview/room-worker.mjs",
		}
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	safeCfgJSON := strings.ReplaceAll(string(cfgJSON), "</", `<\/`)

	var b strings.Builder
	b.WriteString("<!doctype html>\n")
	fmt.Fprintf(&b, "<html lang=\"%s\" data-theme=\"%s\">\n", html.EscapeString(locale), html.EscapeString(theme))
	b.WriteString("<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>%s · Hearthroom Game Preview</title>\n", html.EscapeString(cardName))
	b.WriteString("<style>\n")
	b.WriteString(gamePreviewBaseCSS)
	b.WriteString("\n</style>\n")
	for _, st := range styles {
		b.WriteString(st)
		b.WriteByte('\n')
	}
	b.WriteString("</head>\n<body>\n")
	fmt.Fprintf(&b, "<div data-chat=\"root\" data-theme=\"%s\" data-chrome=\"shell\" lang=\"%s\">\n", html.EscapeString(theme), html.EscapeString(locale))
	b.WriteString("  <div data-chat=\"messages\" class=\"hr-preview-messages\">\n")
	b.WriteString("    <div data-chat=\"message\" data-role=\"ai\"><div data-chat=\"message-body\">")
	b.WriteString(html.EscapeString(welcomeText))
	b.WriteString("</div></div>\n")
	b.WriteString("  </div>\n")
	b.WriteString("  <div data-chat=\"composer\" class=\"hr-preview-composer\">\n")
	b.WriteString("    <textarea data-chat=\"input\" rows=\"1\" placeholder=\"Local synthetic game preview · 0 credits\"></textarea>\n")
	b.WriteString("  </div>\n")
	b.WriteString("  <div id=\"stage\" data-chat=\"author-stage\" data-stage=\"closed\" hidden></div>\n")
	b.WriteString("</div>\n")
	b.WriteString("<script>window.__HR_GAME_PREVIEW_CONFIG__ = " + safeCfgJSON + ";</script>\n")
	b.WriteString("<script src=\"/__hr_preview/game-sdk.js\"></script>\n")
	if opts.Players > 0 {
		b.WriteString("<script src=\"/__hr_preview/room-bridge.js\"></script>\n")
	}
	for _, sc := range scripts {
		b.WriteString(sc)
		b.WriteByte('\n')
	}
	b.WriteString("</body>\n</html>\n")
	return b.String(), nil
}

// LoadGameReplies loads a JSON object mapping context/tool keys to mock responses.
func LoadGameReplies(filePath string) (map[string]any, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", filePath, err)
	}
	return out, nil
}

func buildLocalPreviewManifest(cardDir string) (game.AssetManifest, error) {
	m, _, err := game.ScanAssets(cardDir, false)
	if err != nil {
		return game.AssetManifest{}, fmt.Errorf("scan local assets: %w", err)
	}
	out := game.AssetManifest{Version: 1, Assets: make(map[string]game.Asset, len(m.Assets))}
	for k, a := range m.Assets {
		if a.Path != "" {
			a.URL = "/gh/" + strings.TrimLeft(path.Clean("/"+a.Path), "/")
		}
		out.Assets[k] = a
	}
	return out, nil
}

func rewriteLaunchManifest(script string, local game.AssetManifest) string {
	before, rest, ok := strings.Cut(script, gameManifestStart)
	if ok {
		payload, after, okEnd := strings.Cut(rest, gameManifestEnd)
		if okEnd {
			merged := mergePreviewManifest(payload, local)
			if encoded, err := json.Marshal(merged); err == nil {
				script = before + gameManifestStart + string(encoded) + gameManifestEnd + after
			}
		}
	}
	// Fallback rewrite for rules that embed relative assets/ URLs directly.
	script = strings.ReplaceAll(script, `"url":"assets/`, `"url":"/gh/`)
	script = strings.ReplaceAll(script, `"url": "assets/`, `"url": "/gh/`)
	return script
}

func mergePreviewManifest(existingJSON string, local game.AssetManifest) game.AssetManifest {
	merged := game.AssetManifest{Version: 1, Assets: make(map[string]game.Asset, len(local.Assets))}
	var embedded game.AssetManifest
	if json.Unmarshal([]byte(existingJSON), &embedded) == nil {
		for k, a := range embedded.Assets {
			if a.Path != "" && (a.URL == "" || strings.HasPrefix(a.URL, "assets/")) {
				a.URL = "/gh/" + strings.TrimLeft(path.Clean("/"+a.Path), "/")
			} else if strings.HasPrefix(a.URL, "assets/") {
				a.URL = "/gh/" + strings.TrimPrefix(a.URL, "assets/")
			}
			merged.Assets[k] = a
		}
	}
	for k, a := range local.Assets {
		merged.Assets[k] = a
	}
	return merged
}

func escapeClosingTag(s, tag string) string {
	re := regexp.MustCompile(`(?i)</` + tag)
	return re.ReplaceAllString(s, `<\/`+tag)
}

var gameAssetMIME = map[string]string{
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".html":  "text/html; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".mp3":   "audio/mpeg",
	".ogg":   "audio/ogg",
	".wav":   "audio/wav",
	".m4a":   "audio/mp4",
	".mp4":   "video/mp4",
	".webm":  "video/webm",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".wasm":  "application/wasm",
}

// gameAssetsHandler serves local card assets under /gh/ strictly confined to assetsDir via os.OpenRoot.
func gameAssetsHandler(assetsDir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimLeft(path.Clean("/"+r.URL.Path), "/")
		if rel == "" || !gamecontract.RelativePath(rel) {
			http.NotFound(w, r)
			return
		}
		root, err := os.OpenRoot(assetsDir)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		f, err := root.Open(rel)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		ext := strings.ToLower(path.Ext(rel))
		if media.EngineFormat(rel) != "" {
			if !st.Mode().IsRegular() || st.Size() > media.FileLimit {
				http.Error(w, "Invalid asset size", http.StatusBadRequest)
				return
			}
			data, err := io.ReadAll(io.LimitReader(f, st.Size()+1))
			if err != nil || int64(len(data)) != st.Size() {
				http.Error(w, "Cannot read asset", http.StatusBadRequest)
				return
			}
			if _, err := media.ValidateEngine(rel, data); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.ServeContent(w, r, st.Name(), st.ModTime(), bytes.NewReader(data))
			return
		}
		if ct, ok := gameAssetMIME[ext]; ok {
			w.Header().Set("Content-Type", ct)
		} else if ct := mime.TypeByExtension(ext); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	})
}

// Exact 29 --chat-* theme variables from the real sandbox shell (shell.css) so
// game-barrier, game-hud-kit, ai-player-roster and cards render identically in dark/light mode.
const gamePreviewBaseCSS = `@layer lt-base {
html, body { margin: 0; padding: 0; width: 100%; height: 100%; overflow: hidden; }
[data-theme="dark"] {
  --chat-bg: #17181a; --chat-surface: #1e1f24; --chat-text: #fff; --chat-text-muted: #c5c5c5; --chat-border: #333; --chat-accent: #ff6d97; --chat-danger: #e5484d;
  --chat-bubble-user-bg: var(--chat-bg); --chat-bubble-ai-bg: var(--chat-bg); --chat-bubble-text: var(--chat-text); --chat-share-pick-bg: #2c2e32;
  --chat-composer-bg: #17181a; --chat-composer-text: #fff; --chat-shortcut-bg: #2c2e32; --chat-shortcut-text: #fff;
  --chat-input-bg: #1e1f24; --chat-input-text: #fff; --chat-input-placeholder: #c5c5c5; --chat-input-border: #ff6d97;
  --chat-modal-bg: #17181a; --chat-modal-surface: #2c2e32; --chat-modal-text: #fff; --chat-modal-muted: #c5c5c5; --chat-modal-accent: #ff6d97;
  --chat-modal-input-bg: #1e1f24; --chat-modal-input-text: #fff; --chat-modal-cancel-bg: #ffb7cc; --chat-modal-btn-bg: #33353b; --chat-modal-btn-border: transparent;
  --chat-more-item-bg: var(--chat-modal-surface);
}
[data-theme="light"] {
  --chat-bg: #fff; --chat-surface: #f5f8fc; --chat-text: #212226; --chat-text-muted: #8d949d; --chat-border: #e5e7eb; --chat-accent: #17aafd; --chat-danger: #e5484d;
  --chat-bubble-user-bg: var(--chat-bg); --chat-bubble-ai-bg: var(--chat-bg); --chat-bubble-text: var(--chat-text); --chat-share-pick-bg: #e6e6e6;
  --chat-composer-bg: #fff; --chat-composer-text: #212226; --chat-shortcut-bg: #f1f4f9; --chat-shortcut-text: #8d949d;
  --chat-input-bg: #f6f8fc; --chat-input-text: #333; --chat-input-placeholder: #8d949d; --chat-input-border: #17aafd;
  --chat-modal-bg: #fff; --chat-modal-surface: #f5f8fc; --chat-modal-text: #212226; --chat-modal-muted: #8d949d; --chat-modal-accent: #17aafd;
  --chat-modal-input-bg: #f6f8fc; --chat-modal-input-text: #212226; --chat-modal-cancel-bg: #f5f8fc; --chat-modal-btn-bg: #fff; --chat-modal-btn-border: #efefef;
  --chat-more-item-bg: var(--chat-modal-surface);
}
[data-chat="root"] {
  position: relative; display: flex; flex-direction: column; width: 100vw; height: 100dvh; overflow: hidden;
  background: var(--chat-bg); color: var(--chat-text);
  font: 15px/1.6 -apple-system, BlinkMacSystemFont, "Helvetica Neue", "PingFang TC", "Noto Sans TC", sans-serif;
}
.hr-preview-messages { flex: 1 1 auto; min-height: 0; overflow: auto; padding: 16px; }
.hr-preview-composer { flex: none; padding: 10px 14px; border-top: 1px solid var(--chat-border); background: var(--chat-composer-bg); }
.hr-preview-composer textarea { width: 100%; box-sizing: border-box; background: var(--chat-input-bg); color: var(--chat-input-text); border: 1px solid var(--chat-border); border-radius: 8px; padding: 6px 10px; font: inherit; resize: none; }
#stage { position: fixed; inset: 0; z-index: 3000; width: 100vw; height: 100dvh; overflow: hidden; background: var(--chat-bg); }
#stage[hidden] { display: none; }
}`

// channelHistories maps each context that reads the card's shared event stream
// to its history declaration. Nothing else of a declaration reaches the page.
func channelHistories(cardDir string) (map[string]json.RawMessage, error) {
	entries, err := os.ReadDir(filepath.Join(cardDir, card.ContextsDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasSuffix(entry.Name(), ".preset.json") {
			continue
		}
		file := filepath.Join(cardDir, card.ContextsDir, entry.Name())
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var declaration struct {
			ID      string          `json:"id"`
			History json.RawMessage `json:"history"`
		}
		if err := json.Unmarshal(raw, &declaration); err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		var history struct {
			From   string `json:"from"`
			Render string `json:"render"`
			Select struct {
				Audience []string `json:"audience"`
			} `json:"select"`
		}
		// Other contexts name their history with a string.
		if json.Unmarshal(declaration.History, &history) != nil || history.From != "channel" {
			continue
		}
		if len(history.Select.Audience) == 0 || !strings.Contains(history.Render, "{{text}}") {
			return nil, fmt.Errorf("%s: a history from the channel needs select.audience and a render containing {{text}}", file)
		}
		out[declaration.ID] = declaration.History
	}
	return out, nil
}
