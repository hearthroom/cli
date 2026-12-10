package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/config"
	"github.com/hearthroom/cli/internal/output"
	"github.com/spf13/cobra"
)

func TestAPIOriginCutoverKeepsExistingGrants(t *testing.T) {
	t.Setenv("HEARTHROOM_API", "")
	t.Setenv(auth.EnvToken, "")
	const arkolink = "https://api.arkolink.com"
	const legacy = "https://api.previous.example"
	const claimedOrigin = "https://api.custom.test"
	const priorClient = "previous_client_Z40oH2vHYZrjNEvfrUm2DGEHyD-5WhubUj_cuxAXZCU"
	store := &config.Store{Dir: t.TempDir()}
	app, _, _ := testApp()
	app.flagConfigDir = store.Dir
	version := &cobra.Command{Use: "version"}
	check := func(cmd *cobra.Command, want string) {
		t.Helper()
		if err := app.init(cmd); err != nil || app.API != want {
			t.Fatalf("API = %q, want %q, error %v", app.API, want, err)
		}
	}
	check(version, arkolink)
	if firstParty := auth.KnownClients[arkolink]; firstParty != "ak_client_Z40oH2vHYZrjNEvfrUm2DGEHyD-5WhubUj_cuxAXZCU" {
		t.Fatal("new installs must use the existing Hearthroom tenant's client")
	}
	cfg := config.Config{Clients: map[string]config.ClientReg{
		claimedOrigin: {ClientID: priorClient, Dynamic: true},
		legacy:        {ClientID: priorClient},
	}}
	if err := store.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	credentials := map[string]config.Credential{
		claimedOrigin: {AccessToken: "fixture-custom", ClientID: priorClient},
	}
	if err := store.SaveCredentials(credentials); err != nil {
		t.Fatal(err)
	}
	check(version, arkolink)
	credentials[legacy] = config.Credential{AccessToken: "fixture-legacy", ClientID: priorClient}
	if err := store.SaveCredentials(credentials); err != nil {
		t.Fatal(err)
	}
	check(version, arkolink)
	t.Setenv(auth.EnvToken, "fixture-env")
	check(version, arkolink)
	t.Setenv(auth.EnvToken, "")
	const secondIssuer = "https://api.second.example"
	cfg.Clients[secondIssuer] = cfg.Clients[legacy]
	if err := store.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	credentials[secondIssuer] = credentials[legacy]
	if err := store.SaveCredentials(credentials); err != nil {
		t.Fatal(err)
	}
	check(version, arkolink)
	delete(credentials, secondIssuer)
	credentials[arkolink] = config.Credential{AccessToken: "fixture-arkolink"}
	if err := store.SaveCredentials(credentials); err != nil {
		t.Fatal(err)
	}
	check(version, arkolink)
	if err := store.SavePendingLogin(config.PendingLogin{API: legacy, ClientID: priorClient, DeviceCode: "fixture-pending", ExpiresAt: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	resume := &cobra.Command{Use: "login"}
	resume.Flags().Bool("resume", true, "")
	if err := app.init(resume); err == nil || !strings.Contains(err.Error(), "auth login --no-wait") {
		t.Fatalf("waiting first-party sign-in: %v", err)
	}
	app.flagAPI = "https://api.custom.test/"
	check(resume, "https://api.custom.test")
	app.flagAPI = ""
	t.Setenv("HEARTHROOM_API", "https://api.custom.test")
	check(resume, "https://api.custom.test")
}

func TestFirstPartyLoginAndDirectLogoutUseCurrentOrigin(t *testing.T) {
	t.Setenv("HEARTHROOM_API", "")
	t.Setenv(auth.EnvToken, "")
	const previous = "https://api.previous.test"
	cliID := auth.KnownClients[config.DefaultAPI]
	var starts, revokes, exchanges, moves atomic.Int32
	var allowMove atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		base := "https://" + r.Host
		if base != config.DefaultAPI {
			t.Errorf("discovery reached %s", base)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": base, "authorization_endpoint": base + "/oauth/authorize",
			"token_endpoint": base + "/oauth/token", "revocation_endpoint": base + "/oauth/revoke",
			"device_authorization_endpoint": base + "/oauth/device_authorization",
		})
	})
	mux.HandleFunc("POST /oauth/device_authorization", func(w http.ResponseWriter, r *http.Request) {
		starts.Add(1)
		if "https://"+r.Host != config.DefaultAPI || r.FormValue("resource") != auth.Resource(config.DefaultAPI) || r.FormValue("client_id") != cliID {
			t.Error("device authorization did not use the current first-party client and audience")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code": "pending-new", "user_code": "ABCDEFGH", "verification_uri": config.DefaultAPI + "/device", "expires_in": 300,
		})
	})
	mux.HandleFunc("POST /oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
		revokes.Add(1)
		if "https://"+r.Host != config.DefaultAPI || r.FormValue("client_id") != cliID ||
			(r.FormValue("token") != "old-refresh" && r.FormValue("token") != "device-refresh") {
			t.Error("logout did not revoke the saved first-party grant at the current origin")
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("grant_type") == "refresh_token" {
			moves.Add(1)
			if "https://"+r.Host != config.DefaultAPI || r.FormValue("resource") != auth.Resource(config.DefaultAPI) ||
				r.FormValue("refresh_token") != "old-refresh" || r.FormValue("client_id") != cliID {
				t.Error("renewal did not use the old grant and current audience")
			}
			if !allowMove.Load() {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "moved-access", "refresh_token": "moved-refresh", "expires_in": 3600,
				"token_type": "Bearer", "resource": auth.Resource(config.DefaultAPI),
			})
			return
		}
		exchanges.Add(1)
		if "https://"+r.Host != config.DefaultAPI || r.FormValue("grant_type") != auth.DeviceGrantType ||
			r.FormValue("device_code") != "pending-new" || r.FormValue("client_id") != cliID {
			t.Error("the new device code was not exchanged at the current origin")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "device-access", "refresh_token": "device-refresh", "expires_in": 3600,
			"token_type": "Bearer", "resource": auth.Resource(config.DefaultAPI),
		})
	})
	mux.HandleFunc("GET /open/v1/me", func(w http.ResponseWriter, r *http.Request) {
		if "https://"+r.Host != config.DefaultAPI || r.Header.Get("Authorization") != "Bearer device-access" {
			t.Error("account lookup did not use the new sign-in")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"nickName": "Fixture"})
	})
	routeOAuthFixture(t, mux)
	store := &config.Store{Dir: t.TempDir()}
	if err := store.SaveConfig(config.Config{Clients: map[string]config.ClientReg{previous: {ClientID: cliID}}}); err != nil {
		t.Fatal(err)
	}
	legacy := map[string]config.Credential{previous: {AccessToken: "old-access", RefreshToken: "old-refresh", ClientID: cliID, Resource: auth.Resource(previous)}}
	if err := store.SaveCredentials(legacy); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLI(t, "auth", "login", "--no-wait", "--config-dir", store.Dir); err != nil {
		t.Fatal(err)
	}
	if pending, ok, err := store.LoadPendingLogin(); err != nil || !ok || pending.API != config.DefaultAPI || starts.Load() != 1 {
		t.Fatalf("new sign-in was not saved at the current origin: %v", err)
	}
	stdout, _, err := runCLI(t, "auth", "logout", "--json", "--config-dir", store.Dir)
	if err != nil || !strings.Contains(stdout, config.DefaultAPI) || revokes.Load() != 1 || exchanges.Load() != 0 || moves.Load() != 0 {
		t.Fatalf("logout result = %q, revocations = %d, error = %v", stdout, revokes.Load(), err)
	}
	if saved, err := store.LoadCredentials(); err != nil || len(saved) != 0 {
		t.Fatalf("logout did not forget the old grant: %v", err)
	}
	if err := store.SaveCredentials(legacy); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLI(t, "auth", "login", "--resume", "--config-dir", store.Dir); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.LoadCredentials(); err != nil || saved[config.DefaultAPI].RefreshToken != "device-refresh" || exchanges.Load() != 1 {
		t.Fatalf("new sign-in was not completed on the current origin: %v", err)
	}
	if _, _, err := runCLI(t, "auth", "logout", "--config-dir", store.Dir); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.LoadCredentials(); err != nil || len(saved) != 0 || revokes.Load() != 3 {
		t.Fatalf("logout left a first-party grant behind, revocations = %d, error = %v", revokes.Load(), err)
	}
	if _, _, err := runCLI(t, "auth", "status", "--config-dir", store.Dir); err == nil ||
		!strings.Contains(err.Error(), "hearthroom auth login") || exchanges.Load() != 1 {
		t.Fatalf("status after logout attempted to sign in again: %v", err)
	}
	allowMove.Store(true)
	if err := store.SaveCredentials(legacy); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCLI(t, "auth", "login", "--no-wait", "--config-dir", store.Dir); err != nil || moves.Load() != 1 {
		t.Fatalf("starting device sign-in tried to renew the saved grant: %v", err)
	}
	if _, _, err := runCLI(t, "auth", "login", "--resume", "--config-dir", store.Dir); err != nil {
		t.Fatal(err)
	}
	if saved, err := store.LoadCredentials(); err != nil || moves.Load() != 2 ||
		saved[previous].MovedTo != config.DefaultAPI || saved[config.DefaultAPI].RefreshToken != "device-refresh" {
		t.Fatalf("completing a new sign-in lost the old card links: %v", err)
	}
}

func routeOAuthFixture(t *testing.T, mux *http.ServeMux) {
	t.Helper()
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.ServerName = "example.com"
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	previousTransport := http.DefaultTransport
	http.DefaultTransport = tr
	t.Cleanup(func() { http.DefaultTransport = previousTransport; tr.CloseIdleConnections() })
}

func TestAuthStatusMovesSavedCommunityGrant(t *testing.T) {
	const previousAPI = "https://api.previous.test"
	const previousClient = "previous_client_Z40oH2vHYZrjNEvfrUm2DGEHyD-5WhubUj_cuxAXZCU"
	for _, tc := range []struct {
		name       string
		failure    string
		explicit   bool
		concurrent bool
		oldRefresh bool
		dynamic    bool
		wantMoves  int32
	}{
		{name: "success with concurrent commands", concurrent: true, wantMoves: 1},
		{name: "unexpected resource is not retried", failure: "wrong_resource", wantMoves: 1},
		{name: "invalid token metadata is not retried", failure: "bad_token", wantMoves: 1},
		{name: "definitive rejection preserves saved credentials", failure: "invalid_resource", wantMoves: 1},
		{name: "expired rejected grant cannot refresh at the old origin", failure: "invalid_grant", oldRefresh: true, wantMoves: 1},
		{name: "dynamic registration cannot migrate a grant", dynamic: true},
		{name: "explicit API stays on the selected origin", explicit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HEARTHROOM_API", "")
			t.Setenv(auth.EnvToken, "")
			store := &config.Store{Dir: t.TempDir()}
			if err := store.SaveConfig(config.Config{Clients: map[string]config.ClientReg{previousAPI: {ClientID: previousClient, Dynamic: tc.dynamic}}}); err != nil {
				t.Fatal(err)
			}
			old := config.Credential{AccessToken: "old-access", RefreshToken: "old-refresh", ClientID: previousClient,
				Resource: auth.Resource(previousAPI), ExpiresAt: time.Now().Add(time.Hour).UTC()}
			if tc.oldRefresh {
				old.ExpiresAt = time.Now().Add(-time.Minute).UTC()
			}
			if err := store.SaveCredentials(map[string]config.Credential{previousAPI: old}); err != nil {
				t.Fatal(err)
			}

			var moves, oldRequests atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
				base := "https://" + r.Host
				_ = json.NewEncoder(w).Encode(map[string]string{"issuer": base, "authorization_endpoint": base + "/oauth/authorize", "token_endpoint": base + "/oauth/token", "revocation_endpoint": base + "/oauth/revoke"})
			})
			mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				if "https://"+r.Host == previousAPI {
					oldRequests.Add(1)
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				moves.Add(1)
				if "https://"+r.Host != config.DefaultAPI || r.Form.Get("grant_type") != "refresh_token" ||
					r.Form.Get("resource") != auth.Resource(config.DefaultAPI) || r.Form.Get("client_id") != previousClient ||
					r.Form.Get("refresh_token") != "old-refresh" {
					t.Error("refresh did not go to the first-party audience with the stored client grant")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if tc.failure == "wrong_resource" {
					_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "unexpected", "refresh_token": "unexpected",
						"expires_in": 3600, "resource": auth.Resource(previousAPI)})
					return
				}
				if tc.failure == "bad_token" {
					_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "unexpected", "refresh_token": "unexpected",
						"expires_in": 0, "token_type": "unexpected", "resource": auth.Resource(config.DefaultAPI)})
					return
				}
				if tc.failure != "" {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]string{"error": tc.failure})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "new-access", "refresh_token": "new-refresh",
					"expires_in": 3600, "token_type": "Bearer", "resource": auth.Resource(config.DefaultAPI), "scope": auth.Scopes})
			})
			var revokes atomic.Int32
			mux.HandleFunc("POST /oauth/revoke", func(w http.ResponseWriter, r *http.Request) {
				revokes.Add(1)
				_ = r.ParseForm()
				if "https://"+r.Host != config.DefaultAPI || r.Form.Get("token") != "new-refresh" {
					t.Error("logout did not revoke the active moved grant")
				}
				w.WriteHeader(http.StatusOK)
			})
			wantAPI, wantBearer := config.DefaultAPI, "Bearer new-access"
			if tc.explicit {
				wantAPI, wantBearer = previousAPI, "Bearer old-access"
			}
			mux.HandleFunc("GET /open/v1/me", func(w http.ResponseWriter, r *http.Request) {
				if tc.failure != "" || tc.dynamic || "https://"+r.Host != wantAPI || r.Header.Get("Authorization") != wantBearer {
					t.Errorf("whoami reached %s with the wrong credential or destination", r.Host)
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"nickName": "Fixture"})
			})
			mux.HandleFunc("GET /v1/me/cards/role-1/shared-state", func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer new-access" {
					t.Error("linked folder did not use the refreshed grant")
				}
				_ = json.NewEncoder(w).Encode(map[string]bool{"platformEnabled": true})
			})
			routeOAuthFixture(t, mux)
			args := []string{"auth", "status", "--json", "--config-dir", store.Dir}
			if tc.explicit {
				args = append(args, "--api", previousAPI)
			}
			logoutApp, _, _ := testApp()
			logoutRoot := logoutApp.rootCommand()
			logoutApp.flagConfigDir = store.Dir
			logout, _, err := logoutRoot.Find([]string{"auth", "logout"})
			if err != nil {
				t.Fatal(err)
			}
			logout.SetContext(context.Background())
			if err := logoutApp.init(logout); err != nil || logoutApp.API != config.DefaultAPI {
				t.Errorf("initialize logout on current origin: %s %v", logoutApp.API, err)
			}
			run := func() {
				stdout, stderr, err := runCLI(t, args...)
				if tc.failure != "" || tc.dynamic {
					if err == nil || !strings.Contains(err.Error(), "hearthroom auth login") {
						t.Errorf("auth status should ask to sign in again, got %q, stderr %q, error %v", stdout, stderr, err)
					}
					return
				}
				if err != nil || !strings.Contains(stdout, wantAPI) {
					t.Errorf("auth status returned %q, stderr %q, error %v", stdout, stderr, err)
				}
			}
			if tc.concurrent {
				done := make(chan struct{})
				go func() { defer close(done); run() }()
				run()
				<-done
			} else {
				run()
			}
			if tc.failure == "wrong_resource" || tc.failure == "bad_token" {
				// An unusable success response may already have consumed the
				// token; a new command must not replay it.
				run()
				old.RefreshUncertain = true
			}
			if moves.Load() != tc.wantMoves {
				t.Fatalf("refresh requests = %d, want %d", moves.Load(), tc.wantMoves)
			}
			stored, err := store.LoadCredentials()
			if err != nil {
				t.Fatal(err)
			}
			if oldRequests.Load() != 0 {
				t.Fatal("the old OAuth token endpoint received a request")
			}
			if tc.failure != "" || tc.dynamic || tc.explicit {
				if stored[previousAPI] != old || stored[config.DefaultAPI].AccessToken != "" {
					t.Fatal("failed or unrequested transfer changed the original grant")
				}
			} else {
				if stored[previousAPI].MovedTo != config.DefaultAPI || stored[previousAPI].AccessToken != "" ||
					stored[previousAPI].RefreshToken != "" || stored[config.DefaultAPI].RefreshToken != "new-refresh" ||
					stored[config.DefaultAPI].ClientID != auth.KnownClients[config.DefaultAPI] {
					t.Fatal("rotated credentials were not saved on the new origin")
				}
				dir := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1", API: previousAPI})
				if _, _, err := runCLI(t, "card", "state", "show", dir, "--config-dir", store.Dir); err != nil {
					t.Fatalf("old linked card folder did not resolve at the current origin: %v", err)
				}
				other := ratingFolder(t, card.State{Target: "owned", RoleID: "role-1", API: "https://other.example"})
				if _, _, err := runCLI(t, "card", "state", "show", other, "--config-dir", store.Dir); err == nil ||
					!strings.Contains(err.Error(), "linked to a different provider") {
					t.Fatal("a folder from an unrelated provider was accepted")
				}
				if err := logout.RunE(logout, nil); err != nil {
					t.Fatal(err)
				}
				signedOut, err := store.LoadCredentials()
				if err != nil || revokes.Load() != 1 || signedOut[config.DefaultAPI].AccessToken != "" ||
					signedOut[previousAPI].MovedTo != config.DefaultAPI {
					t.Fatal("implicit logout initialized before the transfer left the moved grant signed in")
				}
			}
		})
	}
}

// codeProvider is a fake provider that offers sign-in with a code and
// approves on the first poll, plus /open/v1/me for the signed-in account.
func codeProvider(t *testing.T, offerDevice bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		meta := map[string]any{"issuer": base, "authorization_endpoint": base + "/oauth/authorize",
			"token_endpoint": base + "/oauth/token", "registration_endpoint": base + "/oauth/register"}
		if offerDevice {
			meta["device_authorization_endpoint"] = base + "/oauth/device_authorization"
		}
		_ = json.NewEncoder(w).Encode(meta)
	})
	mux.HandleFunc("/oauth/register", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"client_id": "test_client_cli"})
	})
	mux.HandleFunc("/oauth/device_authorization", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code": "fixture_device_code", "user_code": "BCDF-GHJK",
			"verification_uri":          "https://console.example.test/device",
			"verification_uri_complete": "https://console.example.test/device?user_code=BCDF-GHJK",
			"expires_in":                900, "interval": 5,
		})
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("grant_type") != auth.DeviceGrantType || r.PostForm.Get("device_code") != "fixture_device_code" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at_device", "refresh_token": "rt_device",
			"expires_in": 3600, "scope": auth.Scopes, "token_type": "Bearer"})
	})
	mux.HandleFunc("/open/v1/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer at_device" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"nickName": "Tester", "email": "tester@example.test"})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// runCLI executes the command tree with captured output.
func runCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	app, out, errOut := testApp()
	root := app.rootCommand()
	root.SetArgs(args)
	err = root.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// testApp builds an App with captured output and no terminal on stdin.
func testApp() (*App, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	app := &App{Info: BuildInfo{Version: "dev"}, Out: output.Printer{Out: &out, Err: &errOut}, In: strings.NewReader("")}
	return app, &out, &errOut
}

func authTestEnv(t *testing.T) string {
	t.Helper()
	t.Setenv(auth.EnvToken, "")
	for _, k := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		t.Setenv(k, "")
	}
	return t.TempDir()
}

func TestLoginNoWaitThenResume(t *testing.T) {
	dir := authTestEnv(t)
	srv := codeProvider(t, true)

	stdout, _, err := runCLI(t, "auth", "login", "--no-wait", "--json", "--api", srv.URL, "--config-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var started map[string]any
	if err := json.Unmarshal([]byte(stdout), &started); err != nil {
		t.Fatalf("--no-wait --json is not one JSON object: %v\n%s", err, stdout)
	}
	want := map[string]any{
		"user_code": "BCDF-GHJK", "verification_uri": "https://console.example.test/device",
		"expires_in": float64(900),
		"interval":   float64(5),
	}
	if len(started) != len(want) {
		t.Fatalf("keys = %v", started)
	}
	for k, v := range want {
		if started[k] != v {
			t.Fatalf("%s = %v, want %v", k, started[k], v)
		}
	}
	pendingPath := filepath.Join(dir, "pending-login.json")
	info, err := os.Stat(pendingPath)
	if err != nil {
		t.Fatalf("pending request not stored: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("pending mode = %o", info.Mode().Perm())
	}

	stdout, _, err = runCLI(t, "auth", "login", "--resume", "--json", "--api", srv.URL, "--config-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var done struct {
		API   string `json:"api"`
		Scope string `json:"scope"`
		Me    struct {
			Email string `json:"email"`
		} `json:"me"`
	}
	if err := json.Unmarshal([]byte(stdout), &done); err != nil {
		t.Fatalf("--resume --json: %v\n%s", err, stdout)
	}
	if done.API != srv.URL || done.Me.Email != "tester@example.test" || done.Scope != auth.Scopes {
		t.Fatalf("resume result = %+v", done)
	}
	if _, err := os.Stat(pendingPath); !os.IsNotExist(err) {
		t.Fatalf("pending request still present: %v", err)
	}
	creds, _ := (&config.Store{Dir: dir}).LoadCredentials()
	if creds[srv.URL].AccessToken != "at_device" || creds[srv.URL].ClientID != "test_client_cli" {
		t.Fatalf("credential = %+v", creds[srv.URL])
	}
}

func TestLoginNoWaitHumanOutput(t *testing.T) {
	dir := authTestEnv(t)
	srv := codeProvider(t, true)
	stdout, _, err := runCLI(t, "auth", "login", "--no-wait", "--api", srv.URL, "--config-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"BCDF-GHJK", "https://console.example.test/device", "hearthroom auth login --resume"} {
		if !strings.Contains(stdout, s) {
			t.Fatalf("missing %q in:\n%s", s, stdout)
		}
	}
}

func TestLoginNoWaitWithoutDeviceFlow(t *testing.T) {
	dir := authTestEnv(t)
	srv := codeProvider(t, false)
	_, _, err := runCLI(t, "auth", "login", "--no-wait", "--api", srv.URL, "--config-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "--no-wait") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginResumeErrors(t *testing.T) {
	srv := codeProvider(t, true)

	t.Run("nothing pending", func(t *testing.T) {
		dir := authTestEnv(t)
		_, _, err := runCLI(t, "auth", "login", "--resume", "--api", srv.URL, "--config-dir", dir)
		if err == nil || !strings.Contains(err.Error(), "hearthroom auth login --no-wait") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("another API", func(t *testing.T) {
		dir := authTestEnv(t)
		store := &config.Store{Dir: dir}
		_ = store.SavePendingLogin(config.PendingLogin{API: "https://api.other.test", ClientID: "c", DeviceCode: "d",
			Interval: 5, ExpiresAt: time.Now().Add(10 * time.Minute)})
		_, _, err := runCLI(t, "auth", "login", "--resume", "--api", srv.URL, "--config-dir", dir)
		if err == nil || !strings.Contains(err.Error(), "https://api.other.test") || !strings.Contains(err.Error(), "hearthroom auth login --no-wait") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("expired", func(t *testing.T) {
		dir := authTestEnv(t)
		store := &config.Store{Dir: dir}
		_ = store.SavePendingLogin(config.PendingLogin{API: srv.URL, ClientID: "c", DeviceCode: "d",
			Interval: 5, ExpiresAt: time.Now().Add(-time.Minute)})
		_, _, err := runCLI(t, "auth", "login", "--resume", "--api", srv.URL, "--config-dir", dir)
		if err == nil || !strings.Contains(err.Error(), "expired") || !strings.Contains(err.Error(), "hearthroom auth login --no-wait") {
			t.Fatalf("err = %v", err)
		}
		if _, ok, _ := store.LoadPendingLogin(); ok {
			t.Fatal("expired request kept")
		}
	})

	t.Run("flags are exclusive", func(t *testing.T) {
		dir := authTestEnv(t)
		if _, _, err := runCLI(t, "auth", "login", "--resume", "--no-wait", "--api", srv.URL, "--config-dir", dir); err == nil {
			t.Fatal("--resume with --no-wait accepted")
		}
	})
}
