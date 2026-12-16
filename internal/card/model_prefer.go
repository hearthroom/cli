package card

import (
	"encoding/json"
	"fmt"
	"strings"
)

const MaxModelPrefer = 5

// CardModel is card.json `model`: the author's preferred model fallback order
// (`prefer`: 1..5 modelId or series names, never lane/provider codes).
// An empty struct (`{}`) clears the server's stored model.prefer on push;
// a nil pointer omits the key.
type CardModel struct {
	Prefer []string `json:"prefer,omitempty"`
}

func (m *CardModel) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*m = CardModel{}
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return fmt.Errorf("model must be an object: %w", err)
	}
	for k := range obj {
		if k != "prefer" {
			return fmt.Errorf("model.%s is not supported; only model.prefer is allowed", k)
		}
	}
	var out CardModel
	if rawPrefer, ok := obj["prefer"]; ok {
		if err := json.Unmarshal(rawPrefer, &out.Prefer); err != nil {
			return fmt.Errorf("model.prefer must be an array of modelId or group strings: %w", err)
		}
	}
	*m = out
	return nil
}

// CheckModelPrefer validates a single model.prefer list shape (1..5 unique
// trimmed entries without whitespace). Server-side validation checks catalog
// membership and capability coverage.
func CheckModelPrefer(prefix string, prefer []string) []string {
	var problems []string
	if len(prefer) == 0 {
		return []string{fmt.Sprintf("%s.prefer must contain 1 to %d modelId or group entries (run `hearthroom models --author` to list valid values)", prefix, MaxModelPrefer)}
	}
	if len(prefer) > MaxModelPrefer {
		problems = append(problems, fmt.Sprintf("%s.prefer has %d entries; at most %d are allowed", prefix, len(prefer), MaxModelPrefer))
	}
	seen := make(map[string]bool, len(prefer))
	for i, raw := range prefer {
		if raw == "" || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, " \t\r\n") {
			problems = append(problems, fmt.Sprintf("%s.prefer[%d]: %q must be a non-empty modelId or group name without whitespace", prefix, i, raw))
			continue
		}
		key := strings.ToLower(raw)
		if seen[key] {
			problems = append(problems, fmt.Sprintf("%s.prefer[%d]: duplicate entry %q", prefix, i, raw))
			continue
		}
		seen[key] = true
	}
	return problems
}

// CheckCardModel validates card.json's optional `model` field.
// Nil (omitted) and empty `{}` (explicit clear) are valid.
func CheckCardModel(m *CardModel) []string {
	if m == nil || m.Prefer == nil {
		return nil
	}
	return CheckModelPrefer("model", m.Prefer)
}

// CheckContextModelPrefer validates `model.prefer` inside every contexts/*.json entry.
func CheckContextModelPrefer(contexts []json.RawMessage) []string {
	var problems []string
	for _, raw := range contexts {
		var entry struct {
			ID    string `json:"id"`
			Model *struct {
				Prefer []string `json:"prefer"`
			} `json:"model"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil || entry.Model == nil || entry.Model.Prefer == nil {
			continue
		}
		prefix := "contexts"
		if entry.ID != "" {
			prefix = "contexts/" + entry.ID + ".json: model"
		}
		problems = append(problems, CheckModelPrefer(prefix, entry.Model.Prefer)...)
	}
	return problems
}
