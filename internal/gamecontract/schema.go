// Package gamecontract validates game authoring documents using the component
// repository revision recorded in REVISION.
package gamecontract

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schemas/*.json
var schemas embed.FS

//go:embed recipes.json
var recipesJSON []byte

// RecipesJSON returns the pinned canonical recipes catalog from hearthroom/components.
func RecipesJSON() []byte { return recipesJSON }

const schemaURL = "https://hearthroom.github.io/components/contracts/schemas/"

var compiler = sync.OnceValues(func() (*jsonschema.Compiler, error) {
	c := jsonschema.NewCompiler()
	entries, err := fs.ReadDir(schemas, "schemas")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		b, err := schemas.ReadFile("schemas/" + entry.Name())
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if err := c.AddResource(schemaURL+entry.Name(), doc); err != nil {
			return nil, err
		}
	}
	return c, nil
})

var schemaMu sync.Mutex

func Validate(name string, data []byte) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return err
	}
	schemaMu.Lock()
	c, err := compiler()
	var schema *jsonschema.Schema
	if err == nil {
		schema, err = c.Compile(schemaURL + name + ".schema.json")
	}
	schemaMu.Unlock()
	if err != nil {
		return err
	}
	return schema.Validate(doc)
}

var componentKinds = sync.OnceValue(func() []string {
	b, err := schemas.ReadFile("schemas/shared.schema.json")
	if err != nil {
		return nil
	}
	var shared struct {
		Definitions struct {
			ComponentKind struct {
				Enum []string `json:"enum"`
			} `json:"componentKind"`
		} `json:"definitions"`
	}
	if json.Unmarshal(b, &shared) != nil {
		return nil
	}
	return shared.Definitions.ComponentKind.Enum
})

// KnownComponentKind reports whether this build's pinned contract has the
// component kind. Later contract revisions may add kinds.
func KnownComponentKind(kind string) bool {
	for _, known := range componentKinds() {
		if known == kind {
			return true
		}
	}
	return false
}

// RelativePath keeps manifest paths portable across all supported platforms.
func RelativePath(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "\\:\x00")
}

func Encode(value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(value); err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	return buf.Bytes(), nil
}
