package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/config"
	"github.com/hearthroom/cli/internal/preset"
)

const presetSample = `{"suki_response_slots":true,"suki_tool_reply":true,"suki_takeover_last_user_message":true,"suki_material_roles":{"userHistory":"assistant"},"prompts":[{"identifier":"chatHistory","marker":true},{"identifier":"ending","role":"system","content":"{{ruleSlot}} {{writingStyleSlot}} {{perspectiveSlot}} {{lengthSlot}} {{turnInputInstructionSlot}} {{toolReplySlot}} {{lastUserMessage}}"}],"prompt_order":[{"character_id":1,"order":[{"identifier":"chatHistory","enabled":true},{"identifier":"ending","enabled":true}]}]}`
const presetNativeSample = `{"schemaVersion":"hearthroom.st-preset.v1","st":` + presetSample + `,"selection":{"profileId":1,"toolReply":false}}`
const presetFixtureID = "00000000-0000-4000-8000-000000000001"
const previewFixtureID = "00000000-0000-4000-8000-000000000002"

func writePresetFixture(t *testing.T, fixture string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "preset.json")
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPresetCheckOffline(t *testing.T) {
	t.Setenv(auth.EnvToken, "")
	for _, tc := range []struct {
		name, fixture, contains string
		invalid                 bool
	}{
		{"slots", presetSample, `"profileId": 1`, false},
		{"native selection", presetNativeSample, `"toolReply": false`, false},
		{"boolean", strings.Replace(presetSample, `"suki_tool_reply":true`, `"suki_tool_reply":"true"`, 1), "suki_tool_reply", true},
		{"user history role", strings.Replace(presetSample, `"assistant"`, `"developer"`, 1), "suki_material_roles", true},
		{"misplaced slot", strings.Replace(presetSample, `"role":"system"`, `"role":"user"`, 1), "after chatHistory", false},
		{"duplicate key", strings.Replace(presetSample, "{", `{"suki_tool_reply":false,`, 1), "duplicate", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, _, err := runCLI(t, "preset", "check", writePresetFixture(t, tc.fixture), "--config-dir", t.TempDir(), "--api", "http://127.0.0.1:1", "--json")
			if (err != nil) != tc.invalid || !strings.Contains(stdout, tc.contains) || !json.Valid([]byte(stdout)) {
				t.Fatalf("output %s, error %v", stdout, err)
			}
		})
	}
}

func TestPresetCheckEntryConditions(t *testing.T) {
	for _, tc := range []struct {
		condition, want string
		invalid         bool
	}{
		{`{}`, `"warnings": []`, false},
		{`{"min_turn":1,"max_turn":2,"min_history_chars":0,"max_history_chars":3000,"model_families":["gemini"]}`, `"warnings": []`, false},
		{`{"model_families":[]}`, `"warnings": []`, false},
		{`{"max_trun":2}`, "suki_when.max_trun", false},
		{`null`, "suki_when", true},
		{`{"min_turn":"1"}`, "suki_when.min_turn", true},
		{`{"max_turn":0}`, "suki_when.max_turn", true},
		{`{"min_turn":2,"max_turn":1}`, "suki_when", true},
		{`{"min_history_chars":1.5}`, "suki_when.min_history_chars", true},
		{`{"min_history_chars":2,"max_history_chars":1}`, "suki_when", true},
		{`{"model_families":[null]}`, "suki_when.model_families", true},
		{`{"model_families":["Gemini"]}`, "suki_when.model_families", true},
	} {
		t.Run(tc.condition, func(t *testing.T) {
			fixture := strings.Replace(presetSample, `"identifier":"ending","role":`, `"identifier":"ending","suki_when":`+tc.condition+`,"role":`, 1)
			stdout, _, err := runCLI(t, "preset", "check", writePresetFixture(t, fixture), "--config-dir", t.TempDir(), "--api", "http://127.0.0.1:1", "--json")
			if (err != nil) != tc.invalid || !strings.Contains(stdout, tc.want) || !json.Valid([]byte(stdout)) {
				t.Fatalf("output %s, error %v", stdout, err)
			}
		})
	}
}

func TestPresetCheckResponsePreferenceConditions(t *testing.T) {
	for _, tc := range []struct {
		name, condition, want string
		prefix, invalid       bool
	}{
		{"valid", `{"agencies":["protect","coauthor"],"perspectives":["card"],"lengths":["target"],"paces":["linger"],"styles":[],"min_length_target":800,"max_length_target":950}`, `"warnings": []`, false, false},
		{"warn before history", `{"styles":["guided"]}`, "may reduce prompt-cache reuse", true, false},
		{"legacy option", `{"lengths":["balanced"]}`, "suki_when.lengths", false, true},
		{"invalid member", `{"paces":[null]}`, "suki_when.paces", false, true},
		{"not a list", `{"agencies":"protect"}`, "suki_when.agencies", false, true},
		{"reversed bounds", `{"min_length_target":800,"max_length_target":700}`, "suki_when.min_length_target", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := strings.Replace(presetSample, `"identifier":"ending","role":`, `"identifier":"ending","suki_when":`+tc.condition+`,"role":`, 1)
			if tc.prefix {
				fixture = strings.Replace(fixture, `{"identifier":"chatHistory","enabled":true}`, `{"identifier":"prefix","enabled":true},{"identifier":"chatHistory","enabled":true}`, 1)
				fixture = strings.Replace(fixture, `"prompts":[`, `"prompts":[{"identifier":"prefix","role":"system","content":"Synthetic","suki_when":`+tc.condition+`},`, 1)
			}
			stdout, _, err := runCLI(t, "preset", "check", writePresetFixture(t, fixture), "--json")
			if (err != nil) != tc.invalid || !strings.Contains(stdout, tc.want) || !json.Valid([]byte(stdout)) {
				t.Fatalf("output %s, error %v", stdout, err)
			}
		})
	}
}

func TestPresetWorkflowUsesOwnerRoutes(t *testing.T) {
	t.Setenv(auth.EnvToken, "fixture")
	const condition = `{"min_turn":1,"max_turn":2,"model_families":["gemini"],"future_key":{"keep":true}}`
	source := strings.Replace(presetSample, `"identifier":"ending","role":`, `"identifier":"ending","suki_when":`+condition+`,"role":`, 1)
	editable := strings.Replace(presetNativeSample, presetSample, source, 1)
	out := t.TempDir()
	var mu sync.Mutex
	calls := make(map[string]int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/open/v1")
		calls[r.Method+" "+path]++
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing bearer")
		}
		if strings.HasSuffix(path, "/confirm") || strings.HasSuffix(path, "/revisions") {
			if r.Header.Get("Idempotency-Key") == "" {
				t.Error("missing idempotency key")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		var payload map[string]json.RawMessage
		switch r.Method + " " + path {
		case "GET /me":
			io.WriteString(w, `{"accountNumId":123}`)
		case "POST /preset-imports/preview":
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			defer f.Close()
			raw, _ := io.ReadAll(f)
			if string(raw) != source || r.FormValue("profileId") != "1" {
				t.Error("preview file or profile changed")
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"previewId":"`+previewFixtureID+`","version":1,"selectionDigest":"fixture-digest"}`)
		case "POST /preset-imports/" + previewFixtureID + "/confirm":
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if string(payload["selectionDigest"]) != `"fixture-digest"` || string(payload["expectedPreviewVersion"]) != "1" {
				t.Error("confirm did not use preview receipt")
			}
			w.WriteHeader(201)
			io.WriteString(w, `{"presetId":"`+presetFixtureID+`","revisionId":"`+previewFixtureID+`","version":1}`)
		case "GET /presets":
			if r.URL.Query().Get("cursor") == "" {
				io.WriteString(w, `{"items":[{"id":"`+presetFixtureID+`","title":"Fixture","version":1}],"nextCursor":"next","quota":{"used":1,"limit":50}}`)
			} else {
				io.WriteString(w, `{"items":[{"id":"`+previewFixtureID+`","title":"Further","version":2}],"quota":{"used":2,"limit":50}}`)
			}
		case "GET /presets/" + presetFixtureID:
			if calls["GET "+path] == 1 {
				// A save changed the content after the first metadata read.
				io.WriteString(w, `{"title":"Original title","headRevisionId":"`+presetFixtureID+`","version":2}`)
				return
			}
			io.WriteString(w, `{"title":"Original title","headRevisionId":"`+previewFixtureID+`","version":3,"recommendedModels":["series:Fixture"],"purpose":"general"}`)
		case "GET /presets/" + presetFixtureID + "/export":
			io.WriteString(w, source)
		case "GET /presets/" + presetFixtureID + "/content":
			io.WriteString(w, `{"revision":{"revisionId":"`+previewFixtureID+`","version":1,"document":`+editable+`}}`)
		case "POST /presets/" + presetFixtureID + "/revisions":
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if string(payload["document"]) != editable {
				t.Error("revise changed the edited document")
			}
			if string(payload["title"]) != `"Original title"` || string(payload["recommendedModels"]) != `["series:Fixture"]` || string(payload["expectedVersion"]) != "3" {
				t.Error("revise lost metadata or expected version")
			}
			w.WriteHeader(409)
			io.WriteString(w, `{"error":"preset_conflict"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	run := func(args ...string) (string, error) {
		stdout, _, err := runCLI(t, append([]string{"--api", server.URL, "--config-dir", out, "--json", "preset"}, args...)...)
		return stdout, err
	}
	if _, err := run("push", writePresetFixture(t, source), "--create", "--title", "Fixture"); err != nil {
		t.Fatal(err)
	}
	if stdout, err := run("list"); err != nil || !strings.Contains(stdout, "Further") {
		t.Fatalf("list: %s, %v", stdout, err)
	}
	for _, format := range []string{"st", "hearthroom"} {
		path := filepath.Join(out, format+".json")
		stdout, err := run("pull", presetFixtureID, "--out", path, "--format", format)
		if err != nil {
			t.Fatal(err)
		}
		expected := source
		if format == "hearthroom" {
			expected = editable
			if !strings.Contains(stdout, `"version": 3`) {
				t.Fatalf("edit export did not identify the asset version after publication: %s", stdout)
			}
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != expected {
			t.Fatalf("pull %s: file %q, error %v", format, raw, err)
		}
		if _, err := run("pull", presetFixtureID, "--out", path, "--format", format); err == nil {
			t.Fatal("pull overwrote existing export")
		}
	}
	_, err := run("push", filepath.Join(out, "hearthroom.json"), "--id", presetFixtureID, "--expected-version", "3")
	if err == nil || !strings.Contains(err.Error(), "preset_conflict") {
		t.Fatalf("expected conflict, got %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls["POST /presets/"+presetFixtureID+"/revisions"] != 1 || calls["GET /presets"] != 2 {
		t.Fatalf("unexpected retries or pagination: %v", calls)
	}
	if calls["GET /presets/"+presetFixtureID+"/content"] != 2 {
		t.Fatal("editing export did not retry after the head changed")
	}
}

func TestPresetImportRetriesSameConfirmation(t *testing.T) {
	t.Setenv(auth.EnvToken, "fixture")
	var mu sync.Mutex
	var previews, confirmations int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/open/v1/me":
			io.WriteString(w, `{"accountNumId":123}`)
		case "/open/v1/preset-imports/preview":
			previews++
			io.WriteString(w, `{"previewId":"`+previewFixtureID+`","version":3,"selectionDigest":"same-digest"}`)
		case "/open/v1/preset-imports/" + previewFixtureID + "/confirm":
			confirmations++
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if r.Header.Get("Idempotency-Key") != "same-operation" || in["expectedPreviewVersion"] != float64(3) ||
				in["selectionDigest"] != "same-digest" || in["title"] != "Fixture" {
				t.Error("confirmation retry changed the original request")
			}
			if confirmations == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				io.WriteString(w, `{"error":"temporarily_unavailable","detail":"fixture private content"}`)
				return
			}
			io.WriteString(w, `{"presetId":"`+presetFixtureID+`","revisionId":"`+previewFixtureID+`","version":1}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	file := writePresetFixture(t, presetSample)
	oldAPI := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	storeDir := t.TempDir()
	args := []string{"preset", "push", file, "--create", "--title", "Fixture", "--api", oldAPI,
		"--config-dir", storeDir, "--operation-id", "same-operation", "--json"}
	_, _, err := runCLI(t, args...)
	if err == nil || !strings.Contains(err.Error(), "--operation-id same-operation") || strings.Contains(err.Error(), "fixture private content") {
		t.Fatalf("expected a private recovery prompt, got %v", err)
	}
	changed := append([]string(nil), args...)
	changed[5] = "Different title"
	if _, _, err := runCLI(t, changed...); err == nil || !strings.Contains(err.Error(), "different preset save") {
		t.Fatalf("changing the inputs before retry should fail, got %v", err)
	}
	app, out, _ := testApp()
	app.Store = &config.Store{Dir: storeDir}
	app.API = srv.URL
	app.client = api.New(srv.URL, "", "test", nil)
	app.client.Token = auth.Source(app.Store, app.client)
	app.client.EquivalentOrigins = []string{oldAPI}
	app.Out.JSON = true
	raw, report, err := preset.Read(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.pushPreset(context.Background(), file, raw, report, "", "Fixture", 0, "same-operation"); err != nil ||
		!strings.Contains(out.String(), presetFixtureID) {
		t.Fatalf("retry after switching origin: %s, %v", out.String(), err)
	}
	mu.Lock()
	defer mu.Unlock()
	if previews != 1 || confirmations != 2 {
		t.Fatalf("%d previews, %d confirmations", previews, confirmations)
	}
}
