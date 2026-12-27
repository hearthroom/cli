package game

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"unicode/utf8"
)

// A trace is an ordered projection, never a save or a list of executable calls.
// Decode tokens rather than silently accepting duplicate keys or case aliases.
type record = map[string]any

var (
	code     = regexp.MustCompile(`^[\pL\pN_][\pL\pN\pM_.:-]*$`)
	pointer  = regexp.MustCompile(`^(/([\pL\pN\pM_.:-]|~[01])*)*$`)
	badTrace = errors.New("invalid_trace: expected a game test trace or a version 1 summary")
)

func decodeValue(d *json.Decoder, depth int) (any, error) {
	// The deepest supported shape is a row with a map of scalar fields.
	if depth > 5 {
		return nil, badTrace
	}
	tok, err := d.Token()
	if err != nil {
		return nil, badTrace
	}
	switch tok {
	case json.Delim('{'):
		m := record{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			if err != nil || !ok {
				return nil, badTrace
			}
			if _, exists := m[key]; exists {
				return nil, badTrace
			}
			v, err := decodeValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			m[key] = v
		}
		if end, err := d.Token(); err != nil || end != json.Delim('}') {
			return nil, badTrace
		}
		return m, nil
	case json.Delim('['):
		list := []any{}
		for d.More() {
			v, err := decodeValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		if end, err := d.Token(); err != nil || end != json.Delim(']') {
			return nil, badTrace
		}
		return list, nil
	}
	return tok, nil
}

func isCode(v any) bool { s, ok := v.(string); return ok && code.MatchString(s) }

func integer(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil && i >= 0 && i <= 1<<53-1
}

func stringsOnly(v any, valid *regexp.Regexp, unique bool) bool {
	list, ok := v.([]any)
	if !ok {
		return false
	}
	seen := map[string]bool{}
	for _, x := range list {
		s, ok := x.(string)
		if !ok || !valid.MatchString(s) || unique && seen[s] {
			return false
		}
		seen[s] = true
	}
	return true
}

var receiptFields = []string{"at", "source", "kind", "input", "branch", "clocks"}
var actionFields = []string{"at", "command", "choice", "events", "reason", "before", "after", "changes", "values", "branch", "clocks"}

func validField(k string, v any, phase string, paths []any) bool {
	switch k {
	case "at":
		if v == nil {
			return phase == "applied"
		}
		pair, ok := v.([]any)
		if !ok || len(pair) != 2 {
			return false
		}
		_, a := integer(pair[0])
		_, b := integer(pair[1])
		return a && b
	case "events":
		return stringsOnly(v, code, false)
	case "changes":
		return stringsOnly(v, pointer, true)
	case "input", "before", "after", "clocks", "values":
		fields, ok := v.(record)
		if !ok {
			return false
		}
		if k == "values" && len(fields) != len(paths) {
			return false
		}
		for key, value := range fields {
			if k == "values" {
				if !slices.Contains(paths, any(key)) {
					return false
				}
				if _, ok := value.(json.Number); !ok {
					return false
				}
				continue
			}
			if !isCode(key) {
				return false
			}
			if k == "clocks" {
				if _, ok := integer(value); !ok {
					return false
				}
				continue
			}
			switch value.(type) {
			case json.Number, bool:
			default:
				if !isCode(value) {
					return false
				}
			}
		}
		return true
	default:
		return isCode(v)
	}
}

type identity struct {
	ID         string
	Occurrence int64
}

func keyOf(row record) identity {
	id, _ := row["id"].(string)
	occurrence := int64(1)
	if n, ok := integer(row["occurrence"]); ok {
		occurrence = n
	}
	return identity{id, occurrence}
}

func checkRows(run record, phase string, fields []string) error {
	raw, exists := run[phase]
	if !exists {
		return nil
	}
	rows, ok := raw.([]any)
	if !ok {
		return badTrace
	}
	paths, _ := run["paths"].([]any)
	seen := map[identity]bool{}
	times := map[[2]int64]bool{}
	for i, v := range rows {
		fail := func(field string) error { return fmt.Errorf("invalid_trace: check %s step %d (%s)", phase, i+1, field) }
		row, ok := v.(record)
		if !ok {
			return fail("row")
		}
		if run["alignment"] == "id" {
			key := keyOf(row)
			if !isCode(key.ID) || seen[key] {
				return fail("id")
			}
			if x, has := row["occurrence"]; has {
				if n, valid := integer(x); !valid || n < 1 {
					return fail("occurrence")
				}
			}
			seen[key] = true
		}
		for k, value := range row {
			if run["alignment"] == "id" && (k == "id" || k == "occurrence") {
				continue
			}
			if !slices.Contains(fields, k) {
				return fail("unexpected field")
			}
			if !validField(k, value, phase, paths) {
				return fail(k)
			}
		}
		if pair, ok := row["at"].([]any); ok {
			tick, _ := integer(pair[0])
			seq, _ := integer(pair[1])
			coord := [2]int64{tick, seq}
			if times[coord] {
				return fail("duplicate at")
			}
			times[coord] = true
		}
		if phase == "applied" && (len(paths) > 0) != (row["values"] != nil) {
			return fail("values")
		}
		if run["profile"] == "game-core" {
			if row["command"] == nil || row["events"] == nil || row["changes"] == nil {
				return fail("game-core fields")
			}
		} else if _, has := row["at"]; !has {
			return fail("at")
		}
	}
	return nil
}

func parseTrace(raw []byte) (record, error) {
	if !utf8.Valid(raw) {
		return nil, badTrace
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := decodeValue(dec, 0)
	run, ok := v.(record)
	if err != nil || !ok {
		return nil, badTrace
	}
	if _, err = dec.Token(); err != io.EOF {
		return nil, badTrace
	}
	for name, val := range run {
		switch name {
		case "version", "rules", "scope", "start", "profile", "alignment", "complete", "received", "applied":
		case "build", "model":
			if !isCode(val) {
				return nil, badTrace
			}
		case "paths":
			if !stringsOnly(val, pointer, true) {
				return nil, badTrace
			}
		default:
			return nil, badTrace
		}
	}
	if _, ok := integer(run["version"]); !ok {
		return nil, badTrace
	}
	for _, name := range []string{"rules", "scope", "start", "profile"} {
		if !isCode(run[name]) {
			return nil, fmt.Errorf("invalid_trace: check %s", name)
		}
	}
	if _, ok := run["complete"].(bool); !ok {
		return nil, badTrace
	}
	if run["alignment"] != "position" && run["alignment"] != "id" {
		return nil, badTrace
	}
	_, recv := run["received"]
	_, apply := run["applied"]
	if paths, _ := run["paths"].([]any); len(paths) > 0 && !apply {
		return nil, badTrace
	}
	if recv && apply && run["alignment"] == "position" {
		return nil, badTrace
	}
	if run["profile"] == "game-core" && (recv || run["alignment"] != "position" || run["paths"] == nil) {
		return nil, badTrace
	}
	if err := checkRows(run, "received", receiptFields); err != nil {
		return nil, err
	}
	if err := checkRows(run, "applied", actionFields); err != nil {
		return nil, err
	}
	return run, nil
}

// Do not overwrite an input, a previous baseline or a file behind a symlink.
func writeTrace(path string, raw []byte) error {
	if _, err := parseTrace(raw); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("trace_create: choose a new file in a writable directory")
	}
	_, err = f.Write(raw)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		os.Remove(path)
		return errors.New("trace_write: could not finish writing the trace")
	}
	return nil
}
