package component

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/hearthroom/cli/internal/cardtools"
	"github.com/hearthroom/cli/internal/gamecontract"
)

type localEdit struct {
	name   string
	before []byte
	after  []byte
}

func planTemplates(root *os.Root, packages []Package) ([]localEdit, error) {
	edits := map[string]localEdit{}
	read := func(name string) ([]byte, error) {
		if edit, ok := edits[name]; ok {
			return edit.after, nil
		}
		b, err := readLocal(root, name, FileLimit)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return b, err
	}
	save := func(name string, before, after []byte) {
		if old, ok := edits[name]; ok {
			before = old.before
		}
		edits[name] = localEdit{name, before, after}
	}

	for _, pkg := range packages {
		for _, ref := range pkg.Manifest.Provides.Contexts {
			data, ok := pkg.Files[ref]
			if !ok {
				return nil, fmt.Errorf("%s: context %s is missing from the hashed package", pkg.Lock.ID, ref)
			}
			var context struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(data, &context); err != nil {
				return nil, err
			}
			if context.ID == "" || !gamecontract.RelativePath(context.ID) || strings.Contains(context.ID, "/") {
				return nil, fmt.Errorf("%s: %s has no valid context ID", pkg.Lock.ID, ref)
			}
			paths := map[string][]byte{"contexts/" + context.ID + ".json": data}
			preset := strings.TrimSuffix(ref, ".json") + ".preset.json"
			if companion, ok := pkg.Files[preset]; ok {
				paths["contexts/"+context.ID+".preset.json"] = companion
			}
			for name, content := range paths {
				old, err := read(name)
				if err != nil {
					return nil, err
				}
				if len(old) > 0 && !sameObject(old, content) {
					return nil, fmt.Errorf("%s conflicts with an authored context", name)
				}
				if len(old) == 0 {
					save(name, old, content)
				}
			}
		}
		for _, ref := range pkg.Manifest.Provides.Tools {
			toolData, ok := pkg.Files[ref]
			if !ok {
				return nil, fmt.Errorf("%s: tools %s are missing from the hashed package", pkg.Lock.ID, ref)
			}
			before, err := read("card.json")
			if err != nil {
				return nil, err
			}
			after, err := mergeToolTemplate(before, toolData)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", ref, err)
			}
			save("card.json", before, after)
		}
		if ref := pkg.Manifest.Provides.Variables; ref != "" {
			data, ok := pkg.Files[ref]
			if !ok {
				return nil, fmt.Errorf("%s: variables %s are missing from the hashed package", pkg.Lock.ID, ref)
			}
			before, err := read("variables.json")
			if err != nil {
				return nil, err
			}
			after, err := mergeVariableTemplate(before, data)
			if err != nil {
				return nil, err
			}
			save("variables.json", before, after)
		}
	}
	result := make([]localEdit, 0, len(edits))
	for _, edit := range edits {
		if !bytes.Equal(edit.before, edit.after) {
			result = append(result, edit)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].name < result[j].name })
	return result, nil
}

func mergeToolTemplate(card, template []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(card, &fields); err != nil {
		return nil, err
	}
	var tools, incoming []json.RawMessage
	if len(fields["tools"]) > 0 {
		if err := json.Unmarshal(fields["tools"], &tools); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(template, &incoming); err != nil {
		return nil, err
	}
	names := map[string]json.RawMessage{}
	for _, item := range tools {
		name, err := templateToolName(item)
		if err != nil {
			return nil, err
		}
		names[name] = item
	}
	for _, item := range incoming {
		name, err := templateToolName(item)
		if err != nil {
			return nil, err
		}
		if old, exists := names[name]; exists {
			if !sameObject(old, item) {
				return nil, fmt.Errorf("tool %s conflicts with an authored tool", name)
			}
			continue
		}
		names[name] = item
		tools = append(tools, item)
	}
	data, err := json.Marshal(tools)
	if err != nil {
		return nil, err
	}
	if _, err := cardtools.Parse(data); err != nil {
		return nil, err
	}
	fields["tools"] = data
	return gamecontract.Encode(fields)
}

func templateToolName(data []byte) (string, error) {
	var tool struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &tool); err != nil {
		return "", err
	}
	if tool.Name == "" {
		return "", errors.New("tool has no name")
	}
	return tool.Name, nil
}

func mergeVariableTemplate(before, incoming []byte) ([]byte, error) {
	var newFields map[string]json.RawMessage
	if err := json.Unmarshal(incoming, &newFields); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(before)) == 0 {
		return incoming, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(before, &fields); err != nil {
		return nil, err
	}
	for key, raw := range newFields {
		old, ok := fields[key]
		if !ok {
			fields[key] = raw
			continue
		}
		if sameObject(old, raw) {
			continue
		}
		if key != "data" && key != "pathRules" {
			return nil, fmt.Errorf("variables.json: template %s conflicts with an authored field", key)
		}
		var existing, added map[string]json.RawMessage
		if err := json.Unmarshal(old, &existing); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &added); err != nil {
			return nil, err
		}
		if existing == nil {
			existing = make(map[string]json.RawMessage)
		}
		for name, value := range added {
			if earlier, found := existing[name]; found && !sameObject(earlier, value) {
				return nil, fmt.Errorf("variables.json: template %s.%s conflicts with an authored field", key, name)
			}
			existing[name] = value
		}
		next, err := json.Marshal(existing)
		if err != nil {
			return nil, err
		}
		fields[key] = next
	}
	return gamecontract.Encode(fields)
}
