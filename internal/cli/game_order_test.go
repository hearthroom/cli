package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReplayOrder(t *testing.T) {
	const head = `{"version":1,"rules":"v1","scope":"test","start":"bay","profile":"book","alignment":"id","complete":true,`
	const rows = `"received":[{"id":"a","kind":"brake","at":[1,1]},{"id":"b","kind":"brake","at":[1,2]}],"applied":[{"id":"a","at":[2,1],"choice":"stop"},{"id":"b","at":null,"reason":"expired"}]}`
	root := t.TempDir()
	a := writeReplay(t, root, "before", head+rows)
	for _, tc := range []struct{ name, input, received, applied, field string }{
		{"order", head + strings.NewReplacer(`"a"`, `"b"`, `"b"`, `"a"`).Replace(strings.Split(rows, `"applied"`)[0]) + `"applied"` + strings.Split(rows, `"applied"`)[1], "order", "", "id"},
		{"late", head + strings.Replace(rows, `[2,1]`, `null`, 1), "", "changed", "at"},
		{"branch", head + strings.Replace(rows, `"choice"`, `"branch":"east","choice"`, 1), "", "changed", "branch"},
		{"earlier", head + strings.Replace(rows, `"kind"`, `"clocks":{"town":2},"kind"`, 1), "changed", "", "clocks"},
		{"repeat", head + strings.Replace(rows, `{"id":"b","at":null,`, `{"id":"a","occurrence":2,"at":[2,2]},{"id":"b","at":null,`, 1), "", "extra", "id"},
		{"lost", head + strings.Replace(rows, `,{"id":"b","at":null,"reason":"expired"}`, "", 1), "", "missing", "id"},
		{"reason", head + strings.Replace(rows, "expired", "cancelled", 1), "", "changed", "reason"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := writeReplay(t, root, "after", tc.input)
			out, err := replayCLI(t, "--json", "game", "compare", a, b)
			var report struct {
				Status            string
				Received, Applied *struct{ Kind, Field string }
			}
			if err != nil || json.Unmarshal([]byte(out), &report) != nil || report.Status != "firstDifference" {
				t.Fatalf("%v %s", err, out)
			}
			if tc.received != "" {
				if report.Received == nil || report.Received.Kind != tc.received || report.Received.Field != tc.field || report.Applied != nil {
					t.Fatal(out)
				}
			} else if report.Received != nil || report.Applied == nil || report.Applied.Kind != tc.applied || report.Applied.Field != tc.field {
				t.Fatal(out)
			}
		})
	}
	for _, bad := range []string{head + strings.Replace(rows, "expired", "private text", 1), head + strings.Replace(rows, "[1,2]", "[1,1]", 1), head + strings.Replace(rows, `"kind"`, `"privateKey"`, 1), head + `"scope":"privateScope",` + rows, head + strings.Replace(rows, `"b"`, `"a"`, 1)} {
		b := writeReplay(t, root, "bad", bad)
		out, err := replayCLI(t, "game", "compare", a, b)
		if err == nil || strings.Contains(out+err.Error(), "private") {
			t.Fatalf("bad file: %s %v", out, err)
		}
	}
}

func TestReplayContextAndCompatibility(t *testing.T) {
	dir := t.TempDir()
	const original = `{"version":1,"rules":"v1","scope":"self","start":"seed1","profile":"publicV1","model":"p1","alignment":"id","complete":true,"received":[{"id":"a","at":[2,1],"kind":"brake","input":{"level":7}}],"applied":[{"id":"a","at":[3,1],"choice":"stop"}]}`
	before := writeReplay(t, dir, "before", original)
	for _, tc := range []struct{ from, to, expect string }{
		{"p1", "p2", `"status": "equal"`},
		{"v1", "v2", `"reason": "rules"`},
		{"self", "shared", `"reason": "scope"`},
		{"seed1", "seed2", `"reason": "start"`},
		{"true", "false", `"status": "incompatible"`},
		{"[3,1]", `null,"reason":"expired"`, `"kind": "brake"`},
		{`"level":7`, `"level":8`, `"choice": "stop"`},
	} {
		after := writeReplay(t, dir, "after", strings.Replace(original, tc.from, tc.to, 1))
		out, err := replayCLI(t, "--json", "game", "compare", before, after)
		if err != nil || !strings.Contains(out, tc.expect) {
			t.Errorf("missing %q (%v) in %s", tc.expect, err, out)
		}
	}
}

func TestReplayOptionalChanges(t *testing.T) {
	root := t.TempDir()
	const head = `{"version":1,"rules":"v1","scope":"test","start":"bay","profile":"book","alignment":"position","complete":true,"applied":[{"at":[1,1]`
	a := writeReplay(t, root, "a", head+`}]}`)
	b := writeReplay(t, root, "b", head+`,"changes":["/score"]}]}`)
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		out, err := replayCLI(t, "--json", "game", "compare", pair[0], pair[1])
		if err != nil || !strings.Contains(out, `"field": "changes"`) {
			t.Fatalf("%v %s", err, out)
		}
	}
}

func TestReplayNumericFields(t *testing.T) {
	root := t.TempDir()
	const head = `{"version":1,"rules":"v1","scope":"test","start":"bay","profile":"book","alignment":"position","complete":true,`
	a := writeReplay(t, root, "a", head+`"applied":[{"at":[2,1],"after":{"x":1,"y":12.30,"z":9007199254740992}}]}`)
	for _, tc := range []struct{ value, want string }{
		{"9007199254740992", `"status": "equal"`},
		{"9007199254740993", `"key": "z"`},
	} {
		b := writeReplay(t, root, "b", head+`"applied":[{"at":[2,1],"after":{"x":1.0,"y":123e-1,"z":`+tc.value+`}}]}`)
		out, err := replayCLI(t, "--json", "game", "compare", a, b)
		if err != nil || !strings.Contains(out, tc.want) {
			t.Errorf("expected %s, got %s %v", tc.want, out, err)
		}
	}
	gap := writeReplay(t, root, "gap", head+`"paths":["/score"],"applied":[{"at":[1,1]}]}`)
	if _, err := replayCLI(t, "game", "compare", gap, gap); err == nil {
		t.Error("missing selected path accepted")
	}
}
