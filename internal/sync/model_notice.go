package sync

import (
	"fmt"
	"slices"
	"strings"
)

// modelNotice is one entry of a save's modelNotices: models the card names that
// have left the catalog, and what play does for a first-time player.
type modelNotice struct {
	ContextID string   `json:"contextId"`
	Retired   []string `json:"retired"`
	NotFound  []string `json:"notFound"`
	Outcome   string   `json:"outcome"`
	Next      *struct {
		ModelID string `json:"modelId"`
		Name    string `json:"name"`
	} `json:"next"`
}

func (n modelNotice) warning() string {
	where, who := "card.json", "New players who have not picked a model"
	if n.ContextID != "" {
		where = "contexts/" + n.ContextID + ".json"
	}
	var parts []string
	if len(n.Retired) > 0 {
		parts = append(parts, "no longer available: "+strings.Join(n.Retired, ", "))
	}
	if len(n.NotFound) > 0 {
		parts = append(parts, "not in the model list (withdrawn or misspelled): "+strings.Join(n.NotFound, ", "))
	}
	if len(parts) == 0 {
		parts = append(parts, "no model can run this context")
	}
	out := fmt.Sprintf("%s: %s.", where, strings.Join(parts, "; "))
	switch {
	case n.Outcome == "model" && n.Next != nil:
		out += fmt.Sprintf(" %s currently get %s.", who, n.Next.Name)
	case n.Outcome == "player_default":
		out += " " + who + " currently get their own default model."
	case n.Outcome == "main_chat":
		out += " " + who + " currently get the main chat's model here."
	case n.Outcome == "unavailable":
		out += " This context cannot call a model until its model is changed or removed."
	}
	return out + " Everything was saved. Run `hearthroom models --author` to pick another model."
}

// noteModels adds the notices to the push's warnings. A push can save in several
// requests that each report the same models; each notice is shown once.
func (r *PushResult) noteModels(notices []modelNotice) {
	for _, n := range notices {
		if w := n.warning(); !slices.Contains(r.Warnings, w) {
			r.Warnings = append(r.Warnings, w)
		}
	}
}
