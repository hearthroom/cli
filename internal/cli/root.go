// Package cli wires the cobra command tree. Each verb group lives in its own
// file and receives the shared *App.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/config"
	"github.com/hearthroom/cli/internal/output"
	"github.com/hearthroom/cli/internal/update"
)

// BuildInfo is stamped by the build.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// App carries the per-invocation state shared by all commands.
type App struct {
	Info    BuildInfo
	Out     output.Printer
	Store   *config.Store
	Cfg     config.Config
	API     string
	Site    string
	jsonOut bool
	// In is where interactive answers are read; interactive reports whether
	// a person is at it (nil: In is a terminal).
	In          io.Reader
	interactive func() bool

	flagAPI, flagSite, flagConfigDir string
	client                           *api.Client
	httpClient                       *http.Client
	communityGrantContext            context.Context
	implicitAPI                      bool
	updates                          <-chan update.Result
}

// NewRoot builds the full command tree without executing it. Documentation
// generators use it so the published manual is exactly what --help says.
func NewRoot(info BuildInfo) *cobra.Command {
	app := &App{Info: info, Out: output.Printer{Out: os.Stdout, Err: os.Stderr}, In: os.Stdin}
	return app.rootCommand()
}

// Main runs the CLI and returns the process exit code.
func Main(ctx context.Context, info BuildInfo, args []string) int {
	app := &App{Info: info, Out: output.Printer{Out: os.Stdout, Err: os.Stderr}, In: os.Stdin}
	root := app.rootCommand()
	root.SetArgs(args)
	code := 0
	if err := root.ExecuteContext(ctx); err != nil {
		code = app.Out.Fail(err)
	}
	app.printUpdateNotice()
	return code
}

// startUpdateCheck runs the daily release check in the background so it
// costs the command nothing; printUpdateNotice reads the answer at exit.
func (a *App) startUpdateCheck(ctx context.Context) {
	if !update.Enabled(a.Info.Version, a.Out.JSON, isTerminal(os.Stderr)) {
		return
	}
	a.updates = update.Start(ctx, a.Store.Dir, a.Info.Version, 2*time.Second)
}

func (a *App) printUpdateNotice() {
	if a.updates == nil {
		return
	}
	select {
	case r, ok := <-a.updates:
		if ok && r.Newer() {
			exe, _ := os.Executable()
			fmt.Fprintln(os.Stderr)
			fmt.Fprintln(os.Stderr, update.Notice(r, exe))
		}
	case <-time.After(1500 * time.Millisecond):
	}
}

// Interactive reports whether questions can be asked on In.
func (a *App) Interactive() bool {
	if a.interactive != nil {
		return a.interactive()
	}
	f, ok := a.In.(*os.File)
	return ok && isTerminal(f)
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func (a *App) rootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "hearthroom",
		Short: "Write, push, validate and import character cards for Hearthroom",
		Long: `hearthroom is the command-line client for Hearthroom.

Cards live in folders you can version and hand to an AI agent. Push a folder to
a private trial card on the connected provider, validate it, play it, pull it
back, or import cards from SillyTavern and MMD. Every command accepts --json.

Agents: start at https://sukisuki.ai/llms.txt for the card model, what needs
sign-in or spends credits, and the Markdown sources of the guide and API reference.
For a card with rules, styles or scripts, read ` + "`hearthroom docs stage`" + `: every function,
event, error and limit of the chat page, offline.
To write a good card, not just move one, install the card-writing skills:
https://github.com/hearthroom/skills (card init and card import also leave an
AGENTS.md in the folder that says so).`,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			return a.init(cmd)
		},
	}
	pf := root.PersistentFlags()
	pf.BoolVar(&a.jsonOut, "json", false, "machine-readable JSON output")
	pf.StringVar(&a.flagAPI, "api", "", "provider API base (default from config or "+config.DefaultAPI+")")
	pf.StringVar(&a.flagSite, "site", "", "community site (default from config or "+config.DefaultSite+")")
	pf.StringVar(&a.flagConfigDir, "config-dir", "", "config directory (default $HEARTHROOM_CONFIG_DIR or the user config dir)")

	root.AddCommand(
		a.versionCommand(),
		a.authCommand(),
	)
	for _, reg := range extraCommands {
		root.AddCommand(reg(a)...)
	}
	// cobra adds `completion` lazily at execution; create it now so the
	// install/uninstall subcommands can hang off it.
	root.InitDefaultCompletionCmd()
	a.addCompletionInstall(root)
	return root
}

func (a *App) init(cmd *cobra.Command) error {
	a.Out.JSON = a.jsonOut
	store, err := config.Open(a.flagConfigDir)
	if err != nil {
		return err
	}
	a.Store = store
	cfg, err := store.LoadConfig()
	if err != nil {
		return err
	}
	a.Cfg = cfg
	base := firstNonEmpty(a.flagAPI, os.Getenv("HEARTHROOM_API"), cfg.API)
	a.client = nil
	a.communityGrantContext = nil
	a.implicitAPI = base == ""
	if a.implicitAPI {
		base = config.DefaultAPI
		if resume, _ := cmd.Flags().GetBool("resume"); resume {
			if pending, ok, _ := store.LoadPendingLogin(); ok && pending.API != "" {
				if pending.API != base && auth.SavedCommunityClient(cfg.Clients[pending.API], pending.ClientID) {
					return output.Exit(4, errors.New("this sign-in code was issued by the previous API address. Get a new code with `hearthroom auth login --no-wait`"))
				}
				base = pending.API
			}
		}
		noWait, _ := cmd.Flags().GetBool("no-wait")
		logout := cmd.Parent() != nil && cmd.Parent().Name() == "auth" && cmd.Name() == "logout"
		if strings.TrimSpace(os.Getenv(auth.EnvToken)) == "" && !noWait && !logout {
			a.communityGrantContext = cmd.Context()
		}
	}
	a.API = config.NormalizeBase(base)
	a.Site = config.NormalizeBase(firstNonEmpty(a.flagSite, os.Getenv("HEARTHROOM_SITE"), cfg.Site, config.DefaultSite))
	if !strings.HasPrefix(a.API, "http://") && !strings.HasPrefix(a.API, "https://") {
		return fmt.Errorf("--api must be an http(s) URL, got %q", a.API)
	}
	presetCheck := cmd.Name() == "check" && cmd.Parent() != nil && cmd.Parent().Name() == "preset"
	offlineDocs := cmd.Parent() != nil && cmd.Parent().Name() == "docs"
	if cmd.Name() != "upgrade" && cmd.Name() != "version" && !presetCheck && !offlineDocs {
		a.startUpdateCheck(cmd.Context())
	}
	return nil
}

// Client returns the API client, built lazily.
func (a *App) Client() *api.Client {
	if a.client == nil {
		a.client = api.New(a.API, a.Site, a.userAgent(), nil)
		if a.httpClient != nil {
			a.client.HTTP = a.httpClient
		}
		if a.API == config.DefaultAPI {
			if a.communityGrantContext != nil {
				a.moveCommunityGrant()
			}
			if creds, err := a.Store.LoadCredentials(); err == nil {
				for origin, saved := range creds {
					if saved.MovedTo == a.API && saved.AccessToken == "" {
						a.client.EquivalentOrigins = append(a.client.EquivalentOrigins, origin)
					}
				}
			}
		}
		a.client.Token = auth.Source(a.Store, a.client)
	}
	return a.client
}

func (a *App) moveCommunityGrant() {
	creds, err := a.Store.LoadCredentials()
	if err != nil || creds[a.API].AccessToken != "" {
		return
	}
	if previous := auth.LegacyCommunityOrigin(a.Cfg, creds); previous != "" {
		ctx, cancel := context.WithTimeout(a.communityGrantContext, 5*time.Second)
		defer cancel()
		if _, err := auth.MoveCommunityGrant(ctx, a.Store, previous, a.client); err != nil {
			a.Out.Note("Could not update the saved sign-in (%v).", err)
		}
	}
}

func (a *App) userAgent() string {
	return fmt.Sprintf("hearthroom-cli/%s (%s/%s)", a.Info.Version, runtime.GOOS, runtime.GOARCH)
}

// RequireAuth prepares the provider and fails early when no token is available.
func (a *App) RequireAuth() error {
	if !auth.HasCredential(a.Store, a.Client().API) {
		return output.Exit(4, auth.ErrNotLoggedIn)
	}
	return nil
}

func (a *App) versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if a.Out.JSON {
				return a.Out.JSONValue(map[string]string{
					"version": a.Info.Version, "commit": a.Info.Commit, "date": a.Info.Date,
					"go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
				})
			}
			a.Out.Line("hearthroom %s (%s, %s) %s/%s", a.Info.Version, a.Info.Commit, a.Info.Date, runtime.GOOS, runtime.GOARCH)
			return nil
		},
	}
}

// openBrowser launches the default browser without external dependencies.
func openBrowser(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		if _, err := exec.LookPath("xdg-open"); err != nil {
			return errors.New("xdg-open is not available")
		}
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
