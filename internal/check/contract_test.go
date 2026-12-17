package check

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
		t.Fatal("embedded SDK keys, capabilities, properties or events differ from the author contract; copy the public sandbox contract to internal/check/sandbox-contract.json")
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
