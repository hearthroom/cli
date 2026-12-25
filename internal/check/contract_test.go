package check

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Compare the embedded SDK with the author's published contract. An internal
// Stage checkout can also validate a candidate before the contract is published.
func TestSandboxSDKContract(t *testing.T) {
	path := os.Getenv("HEARTHROOM_SANDBOX_CONTRACT")
	if path == "" {
		root := os.Getenv("HEARTHROOM_STAGE_SOURCE")
		if root == "" {
			t.Skip("set HEARTHROOM_SANDBOX_CONTRACT to the public contract file")
		}
		path = filepath.Join(root, "contract", "sandbox-contract.json")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stage Contract
	if err := json.Unmarshal(raw, &stage); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(contract.SDK, stage.SDK) || !reflect.DeepEqual(contract.Events, stage.Events) {
		t.Fatal("embedded SDK keys, capabilities, properties or events differ from the author contract; sync internal/check/sandbox-contract.json as docs/testing.md describes")
	}
}

func TestSandboxContractIncludesArchiveAndHistoryBehaviors(t *testing.T) {
	var raw struct {
		SDK struct {
			Archive struct {
				SwitchingActions          []string `json:"switchingActions"`
				SaveReturns               []string `json:"saveReturns"`
				SwitchClosesStage         string   `json:"switchClosesStage"`
				BusyCountsTowardRateLimit bool     `json:"busyCountsTowardRateLimit"`
				Concurrency               string   `json:"concurrency"`
			} `json:"archive"`
			History struct {
				InitialCapabilities struct {
					Available *bool  `json:"available"`
					Reason    string `json:"reason"`
				} `json:"initialCapabilities"`
				SwitchResetSequence string `json:"switchResetSequence"`
			} `json:"history"`
		} `json:"sdk"`
	}
	if err := json.Unmarshal(contractJSON, &raw); err != nil {
		t.Fatal(err)
	}
	wantSwitch := []string{"save", "open", "start", "fork"}
	if !reflect.DeepEqual(raw.SDK.Archive.SwitchingActions, wantSwitch) {
		t.Fatalf("archive.switchingActions = %v, want %v", raw.SDK.Archive.SwitchingActions, wantSwitch)
	}
	wantSave := []string{"id", "current"}
	if !reflect.DeepEqual(raw.SDK.Archive.SaveReturns, wantSave) {
		t.Fatalf("archive.saveReturns = %v, want %v", raw.SDK.Archive.SaveReturns, wantSave)
	}
	if raw.SDK.Archive.SwitchClosesStage == "" {
		t.Fatal("archive.switchClosesStage must document stage closing on conversation switch")
	}
	if !raw.SDK.Archive.BusyCountsTowardRateLimit || raw.SDK.Archive.Concurrency == "" {
		t.Fatal("archive must document BUSY concurrency and rate-limit counting")
	}
	if raw.SDK.History.InitialCapabilities.Available == nil || *raw.SDK.History.InitialCapabilities.Available || raw.SDK.History.InitialCapabilities.Reason != "no_conversation" {
		t.Fatalf("history.initialCapabilities = %+v, want available=false reason=no_conversation", raw.SDK.History.InitialCapabilities)
	}
	if raw.SDK.History.SwitchResetSequence == "" {
		t.Fatal("history.switchResetSequence must document reset sequence")
	}
}

// Rooms are in the published contract before players can use them, so the check says so once.
func TestRoomsAreReportedAsNotOpenYet(t *testing.T) {
	for script, want := range map[string]int{
		`sdk.room.create({}); sdk.room.on; sdk.on("room:change", draw)`: 1,
		`const rooms = sdk.capabilities().rooms`:                        0,
		`// sdk.room.create() later`:                                    0,
	} {
		r := &report{}
		scanScript(script, "script", true, r)
		warnings := 0
		for _, f := range r.findings {
			if f.Level == "warning" && strings.Contains(f.Msg, "multiplayer rooms (sdk.room), which are not open yet") {
				warnings++
			}
		}
		if warnings != want {
			t.Errorf("%s: %d warnings, want %d (%+v)", script, warnings, want, r.findings)
		}
	}
}

// Every capability the contract declares passes card check, including nested
// ones such as workshop.dlc.list; a misspelled nested name is still an error.
func TestDeclaredCapabilitiesPassTheScriptCheck(t *testing.T) {
	findings := func(script string) []string {
		r := &report{}
		scanScript(script, "script", true, r)
		var out []string
		for _, f := range r.findings {
			if f.Level == "error" {
				out = append(out, f.Msg)
			}
		}
		return out
	}
	if !contains(contract.SDK.Capabilities, "context.showRunning") || !contains(contract.SDK.Capabilities, "workshop.dlc.list") {
		t.Fatal("the embedded contract lacks context.showRunning or workshop.dlc")
	}
	for _, capability := range contract.SDK.Capabilities {
		if got := findings("sdk." + capability + "()"); len(got) != 0 {
			t.Errorf("sdk.%s: %v", capability, got)
		}
	}
	if got := findings("const dlc = sdk.workshop.dlc; sdk.workshop.dlc.set.call(null); sdk.save.get.bind(sdk)"); len(got) != 0 {
		t.Errorf("references are flagged: %v", got)
	}
	for _, name := range []string{"workshop.dlc.lists", "workshop.dlcs.list", "context.showRuning"} {
		if got := findings("sdk." + name + "()"); len(got) != 1 {
			t.Errorf("sdk.%s: %v", name, got)
		}
	}
}
