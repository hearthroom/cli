package preset

import (
	"strings"
	"testing"
)

func TestCheckVoiceSlotPlacementAndDuplicates(t *testing.T) {
	t.Run("single voiceSlot before chatHistory passes with no warnings", func(t *testing.T) {
		raw := []byte(`{
			"schemaVersion": "hearthroom.st-preset.v1",
			"st": {
				"prompts": [
					{"identifier": "main", "role": "system", "content": "Rules\n\n{{voiceSlot}}\n\nPersona"},
					{"identifier": "chatHistory", "marker": true},
					{"identifier": "input", "role": "user", "content": "{{lastUserMessage}}"}
				],
				"prompt_order": [{"character_id": 1, "order": [
					{"identifier": "main", "enabled": true},
					{"identifier": "chatHistory", "enabled": true},
					{"identifier": "input", "enabled": true}
				]}]
			},
			"selection": {"profileId": 1}
		}`)
		report, err := Check(raw, nil)
		if err != nil {
			t.Fatalf("Check failed: %v", err)
		}
		if len(report.Warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", report.Warnings)
		}
	})

	t.Run("voiceSlot after chatHistory emits cache warning", func(t *testing.T) {
		raw := []byte(`{
			"prompts": [
				{"identifier": "main", "role": "system", "content": "Rules"},
				{"identifier": "chatHistory", "marker": true},
				{"identifier": "tail", "role": "system", "content": "{{voiceSlot}}"}
			],
			"prompt_order": [{"character_id": 1, "order": [
				{"identifier": "main", "enabled": true},
				{"identifier": "chatHistory", "enabled": true},
				{"identifier": "tail", "enabled": true}
			]}]
		}`)
		report, err := Check(raw, nil)
		if err != nil {
			t.Fatalf("Check failed: %v", err)
		}
		found := false
		for _, w := range report.Warnings {
			if strings.Contains(w, "voiceSlot") && strings.Contains(w, "chatHistory") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected post-history voiceSlot warning, got: %v", report.Warnings)
		}
	})

	t.Run("duplicate voiceSlot emits warning", func(t *testing.T) {
		raw := []byte(`{
			"prompts": [
				{"identifier": "main", "role": "system", "content": "{{voiceSlot}}\nRules\n{{voiceSlot}}"},
				{"identifier": "chatHistory", "marker": true}
			],
			"prompt_order": [{"character_id": 1, "order": [
				{"identifier": "main", "enabled": true},
				{"identifier": "chatHistory", "enabled": true}
			]}]
		}`)
		report, err := Check(raw, nil)
		if err != nil {
			t.Fatalf("Check failed: %v", err)
		}
		found := false
		for _, w := range report.Warnings {
			if strings.Contains(w, "voiceSlot") && strings.Contains(w, "more than once") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected duplicate voiceSlot warning, got: %v", report.Warnings)
		}
	})
}
