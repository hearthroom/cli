package card

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The multiplayer payment rules, kept equal to the server's (provider cardcontext/room.go):
// roomFunding in card.json says how a room may pay for its AI, and room in contexts/<id>.json
// says who pays for that one AI. Single play ignores both.

type contextRoom struct {
	Role          string `json:"role"`
	Optional      bool   `json:"optional"`
	AllowTakeover bool   `json:"allowTakeover"`
}

func strictJSON(raw json.RawMessage, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(into)
}

func emptyList(raw json.RawMessage) bool {
	var list []json.RawMessage
	return len(raw) == 0 || json.Unmarshal(raw, &list) == nil && len(list) == 0
}

func emptyObject(raw json.RawMessage) bool {
	var obj map[string]json.RawMessage
	return json.Unmarshal(raw, &obj) == nil && len(obj) == 0
}

// authorRoomFunding drops the provider's "personal" field from roomFunding on pull,
// keeping the author's fields as they were. With nothing left, the setting is absent.
func authorRoomFunding(raw json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return raw
	}
	if _, ok := fields["personal"]; !ok {
		return raw
	}
	delete(fields, "personal")
	if len(fields) == 0 {
		return nil
	}
	kept, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	return kept
}

// CheckRoomFunding returns the problems in the payment settings of card.json and contexts/.
// {} and null take the setting back.
func CheckRoomFunding(funding json.RawMessage, contexts []json.RawMessage) []string {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	roomPays := false
	if s := string(bytes.TrimSpace(funding)); s != "" && s != "null" && !emptyObject(funding) {
		var f struct {
			Modes         []string `json:"modes"`
			SpendingShown string   `json:"spendingShown"`
			Seated        *bool    `json:"seated"`
			FreeFallback  string   `json:"freeFallback"`
		}
		where := ManifestFile + ": roomFunding"
		if err := strictJSON(funding, &f); err != nil {
			add(`%s accepts only modes, spendingShown, seated and freeFallback`, where)
		} else {
			roomPays = slices.Contains(f.Modes, "host") || slices.Contains(f.Modes, "split")
			modes := slices.Clone(f.Modes)
			slices.Sort(modes)
			if len(modes) == 0 || len(slices.Compact(modes)) != len(f.Modes) || slices.ContainsFunc(modes, func(m string) bool { return m != "host" && m != "split" }) {
				add(`%s.modes must list "host", "split" or both, once each`, where)
			}
			if !slices.Contains([]string{"", "after_room", "each_call"}, f.SpendingShown) {
				add(`%s.spendingShown must be "after_room" or "each_call"`, where)
			}
			if !slices.Contains([]string{"", "skip", "custom"}, f.FreeFallback) {
				add(`%s.freeFallback must be "skip" or "custom"`, where)
			}
		}
	}
	shared := false
	var needed []string
	for _, raw := range contexts {
		// history and include have several shapes; one this struct cannot hold would hide the
		// whole context from the checks below.
		var c struct {
			ID      string          `json:"id"`
			History json.RawMessage `json:"history"`
			Include json.RawMessage `json:"include"`
			Room    json.RawMessage `json:"room"`
		}
		if json.Unmarshal(raw, &c) != nil || len(c.Room) == 0 || string(c.Room) == "null" {
			continue
		}
		where := ContextsDir + "/" + c.ID + ".json: room"
		var room contextRoom
		if strictJSON(c.Room, &room) != nil {
			add("%s accepts only role, optional and allowTakeover", where)
			continue
		}
		switch room.Role {
		case "shared":
			shared = true
			if room.Optional {
				add(`%s.optional applies only to "personal" and "triggered"`, where)
			}
		case "personal", "triggered":
			if room.AllowTakeover {
				add(`%s.allowTakeover applies only to "shared"`, where)
			}
			// Its answer belongs to one member, so it keeps and reads nothing shared.
			if room.Role == "personal" && (string(c.History) != `"none"` || !emptyList(c.Include)) {
				add(`%s: a "personal" context needs "history": "none" and no include`, where)
			}
			if !room.Optional {
				needed = append(needed, c.ID)
			}
		default:
			add(`%s.role must be "shared", "personal" or "triggered"`, where)
		}
	}
	if len(problems) == 0 && roomPays {
		// A card with no AI contexts may still declare roomFunding.modes to open
		// a messages-only room on the site; when contexts exist, at least one must
		// be marked shared for room funding to cover them.
		if len(contexts) > 0 && !shared {
			add(`%s: roomFunding needs at least one context with "room": {"role": "shared"}`, ManifestFile)
		}
		if len(needed) > 0 {
			add(`contexts %s are not covered by host/split room funding; add "optional": true to room if the game can be finished without them`, strings.Join(needed, ", "))
		}
	}
	return problems
}
