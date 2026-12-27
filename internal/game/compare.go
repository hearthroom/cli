package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"os"
	"reflect"
	"slices"
	"strings"
)

// Difference contains the first unmatched pair in one phase. The related
// rows show the same action in the other phase, even when that phase matched.
type Difference struct {
	RelatedLeft  record `json:"relatedLeft,omitempty"`
	RelatedRight record `json:"relatedRight,omitempty"`
	Step         int    `json:"step"`
	Kind         string `json:"kind"`
	Field        string `json:"field"`
	Key          string `json:"key,omitempty"`
	Left         record `json:"left"`
	Right        record `json:"right"`
}

type Comparison struct {
	Summary  string            `json:"summary"`
	Status   string            `json:"status"`
	Reason   string            `json:"reason,omitempty"`
	Phases   []string          `json:"phases"`
	Paths    []any             `json:"paths,omitempty"`
	Versions map[string][2]any `json:"versions,omitempty"`
	Received *Difference       `json:"received,omitempty"`
	Applied  *Difference       `json:"applied,omitempty"`
}

func indexRows(rows []any) map[identity]record {
	found := make(map[identity]record, len(rows))
	for _, r := range rows {
		row := r.(record)
		found[keyOf(row)] = row
	}
	return found
}

// JSON producers may write the same count as 1, 1.0 or 1e0. Compare
// decimals exactly so that adjacent large integers stay distinguishable.
func sameScalar(a, b any) bool {
	if a == b {
		return true
	}
	x, xok := a.(json.Number)
	y, yok := b.(json.Number)
	if !xok || !yok {
		return false
	}
	u, ok := new(big.Rat).SetString(string(x))
	if !ok {
		return false
	}
	v, ok := new(big.Rat).SetString(string(y))
	return ok && u.Cmp(v) == 0
}

// Optional objects only contain scalar fields. Compare their keys in a
// deterministic order, independent of the language that produced the trace.
func fieldDiff(a, b record, name string) (string, bool) {
	x, hasX := a[name]
	y, hasY := b[name]
	if hasX != hasY {
		return "", true
	}
	l, leftMap := x.(record)
	r, rightMap := y.(record)
	if !leftMap || !rightMap {
		return "", !reflect.DeepEqual(x, y)
	}
	if maps.EqualFunc(l, r, sameScalar) {
		return "", false
	}
	keys := slices.AppendSeq(slices.Collect(maps.Keys(l)), maps.Keys(r))
	slices.Sort(keys)
	for _, k := range keys {
		if !sameScalar(l[k], r[k]) {
			return k, true
		}
	}
	return "", true
}

func firstDifference(left, right []any, byID bool, fields []string) *Difference {
	var old, newRows map[identity]record
	if byID {
		old, newRows = indexRows(left), indexRows(right)
	}
	for i := 0; i < max(len(left), len(right)); i++ {
		d := Difference{Step: i + 1, Field: "id"}
		if i < len(left) {
			d.Left = left[i].(record)
		}
		if i < len(right) {
			d.Right = right[i].(record)
		}
		if !byID && (d.Left == nil || d.Right == nil) {
			d.Kind = "length"
			d.Field = "steps"
			return &d
		}
		if byID && keyOf(d.Left) != keyOf(d.Right) {
			missing := d.Left != nil && newRows[keyOf(d.Left)] == nil
			extra := d.Right != nil && old[keyOf(d.Right)] == nil
			switch {
			case missing && extra:
				d.Kind = "replaced"
			case missing:
				d.Kind = "missing"
				d.Right = nil
			case extra:
				d.Kind = "extra"
				d.Left = nil
			default:
				d.Kind = "order"
			}
			return &d
		}
		for _, field := range fields {
			key, changed := fieldDiff(d.Left, d.Right, field)
			if !changed {
				continue
			}
			d.Kind, d.Field, d.Key = "changed", field, key
			return &d
		}
	}
	return nil
}

func matching(run record, phase string, row record) record {
	if row == nil {
		return nil
	}
	key := keyOf(row)
	list, _ := run[phase].([]any)
	for _, v := range list {
		other := v.(record)
		if keyOf(other) == key {
			return other
		}
	}
	return nil
}

func printable(x any) string {
	if x == nil {
		return "none"
	}
	text, _ := json.Marshal(x)
	return string(text)
}

func (d *Difference) sentence(phase string) string {
	prefix := fmt.Sprintf("Step %d (%s): ", d.Step, phase)
	switch d.Kind {
	case "extra":
		return prefix + "the second run has an extra action."
	case "missing":
		return prefix + "the second run is missing an action."
	case "replaced":
		return prefix + "a different action occurred."
	case "order":
		return prefix + "the actions have a different order here."
	case "length":
		return prefix + "one run ended here."
	}
	field := d.Field
	left, right := d.Left[field], d.Right[field]
	if d.Key != "" {
		field = d.Key
		left = left.(record)[field]
		right = right.(record)[field]
	}
	if d.Field == "at" && phase == "applied" && (left == nil || right == nil) {
		if right == nil {
			return prefix + "only the first run applied the action."
		}
		return prefix + "only the second run applied the action."
	}
	if d.Field == "changes" && left != nil && right != nil {
		x, y := left.([]any), right.([]any)
		for i := 0; i < max(len(x), len(y)); i++ {
			if i >= len(x) {
				return prefix + "only the second run changed " + printable(y[i]) + "."
			}
			if i >= len(y) {
				return prefix + "only the first run changed " + printable(x[i]) + "."
			}
			if x[i] != y[i] {
				return prefix + "the changed paths differ at " + printable(x[i]) + " and " + printable(y[i]) + "."
			}
		}
	}
	return fmt.Sprintf("%s%s changed from %s to %s.", prefix, field, printable(left), printable(right))
}

func compareRuns(left, right record) Comparison {
	c := Comparison{Status: "incompatible", Phases: []string{}}
	reject := func(reason string) Comparison {
		c.Reason = reason
		c.Summary = "Cannot compare these runs: check " + reason + "."
		return c
	}
	for _, key := range []string{"model", "build"} {
		if left[key] != right[key] {
			if c.Versions == nil {
				c.Versions = map[string][2]any{}
			}
			c.Versions[key] = [2]any{left[key], right[key]}
		}
	}
	if left["version"] != json.Number("1") || right["version"] != json.Number("1") {
		return reject("version")
	}
	if left["complete"] != true || right["complete"] != true {
		return reject("completeness")
	}
	for _, key := range []string{"rules", "start", "scope", "profile", "alignment", "paths"} {
		if !reflect.DeepEqual(left[key], right[key]) {
			return reject(key)
		}
	}
	c.Paths, _ = left["paths"].([]any)
	count := 0
	for _, phase := range []string{"received", "applied"} {
		a, ok := left[phase].([]any)
		b, other := right[phase].([]any)
		if ok != other {
			return reject("phases")
		}
		if ok {
			c.Phases = append(c.Phases, phase)
			count += len(a) + len(b)
		}
	}
	if count == 0 {
		return reject("empty traces")
	}
	byID := left["alignment"] == "id"
	for _, phase := range c.Phases {
		a, b := left[phase].([]any), right[phase].([]any)
		if phase == "received" {
			c.Received = firstDifference(a, b, byID, receiptFields)
		} else {
			c.Applied = firstDifference(a, b, byID, actionFields)
		}
	}
	if byID {
		if d := c.Received; d != nil {
			d.RelatedLeft = matching(left, "applied", d.Left)
			d.RelatedRight = matching(right, "applied", d.Right)
		}
		if d := c.Applied; d != nil {
			d.RelatedLeft = matching(left, "received", d.Left)
			d.RelatedRight = matching(right, "received", d.Right)
		}
	}
	c.Status = "firstDifference"
	switch {
	case c.Received != nil:
		c.Summary = c.Received.sentence("received")
	case c.Applied != nil:
		c.Summary = c.Applied.sentence("applied")
	default:
		c.Status = "equal"
		c.Summary = "No differences in the recorded fields."
	}
	if left["profile"] == "game-core" && len(c.Paths) == 0 {
		c.Summary += " State values were not recorded."
	}
	return c
}

// Compare reads data only. No project discovery, JavaScript, SDK or replay.
func Compare(before, after string) (Comparison, error) {
	var runs [2]record
	for i, path := range []string{before, after} {
		raw, err := os.ReadFile(path)
		if err != nil {
			return Comparison{}, fmt.Errorf("cannot read trace %d", i+1)
		}
		runs[i], err = parseTrace(raw)
		if err != nil {
			return Comparison{}, fmt.Errorf("trace %d: %w", i+1, err)
		}
	}
	return compareRuns(runs[0], runs[1]), nil
}

func (c Comparison) Details() []string {
	var lines []string
	for _, key := range []string{"build", "model"} {
		if versions, ok := c.Versions[key]; ok {
			lines = append(lines, key+": "+printable(versions))
		}
	}
	if c.Status == "incompatible" {
		return lines
	}
	lines = append(lines, "Compared: "+strings.Join(c.Phases, ", "))
	if len(c.Paths) > 0 {
		lines = append(lines, "Numeric paths: "+printable(c.Paths))
	}
	for _, phase := range c.Phases {
		d := c.Received
		if phase == "applied" {
			d = c.Applied
		}
		if d == nil {
			lines = append(lines, phase+": no recorded difference")
			continue
		}
		if phase == "applied" && c.Received != nil {
			lines = append(lines, d.sentence(phase))
		}
		lines = append(lines, phase+" before: "+printable(d.Left), phase+" after: "+printable(d.Right))
		if d.RelatedLeft != nil || d.RelatedRight != nil {
			other := "received"
			if phase == "received" {
				other = "applied"
			}
			lines = append(lines, "Related "+other+" before: "+printable(d.RelatedLeft), "Related "+other+" after: "+printable(d.RelatedRight))
		}
		if d.Left["reason"] == nil && d.Right["reason"] == nil && d.RelatedLeft["reason"] == nil && d.RelatedRight["reason"] == nil {
			lines = append(lines, "Reason unknown (not recorded).")
		}
	}
	return lines
}
