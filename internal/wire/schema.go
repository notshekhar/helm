package wire

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/notshekhar/helm/internal/ai/jsonschema"
)

// DecodeSchema reads a caller's JSON Schema into pigo's type. pigo keeps
// keywords it doesn't model, but its "type" is a single name, so a list
// ("type": ["string", "null"], what zod emits for nullable fields) is first
// rewritten to the equivalent anyOf.
func DecodeSchema(raw jsontext.Value) (*jsonschema.Schema, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	normalised, err := json.Marshal(typeListsToAnyOf(tree))
	if err != nil {
		return nil, err
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(normalised, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// typeListsToAnyOf walks the whole schema, subschemas included. The
// rewrite is exact: {"type":[A,B], ...rest} accepts what
// {"anyOf":[{"type":A},{"type":B}], ...rest} accepts.
func typeListsToAnyOf(node any) any {
	switch n := node.(type) {
	case []any:
		for i := range n {
			n[i] = typeListsToAnyOf(n[i])
		}
	case map[string]any:
		for k, v := range n {
			n[k] = typeListsToAnyOf(v)
		}
		if types, ok := n["type"].([]any); ok {
			delete(n, "type")
			rewriteTypeList(n, anyOfFor(types))
		}
	}
	return node
}

func anyOfFor(types []any) []any {
	out := make([]any, 0, len(types))
	for _, t := range types {
		out = append(out, map[string]any{"type": t})
	}
	return out
}

// rewriteTypeList adds the type alternatives as an anyOf. A node that
// already has its own anyOf must keep both conditions, so the alternatives
// then go under allOf instead (most providers' strict modes accept anyOf
// but not allOf, hence anyOf when it's free).
func rewriteTypeList(n map[string]any, alternatives []any) {
	if _, taken := n["anyOf"]; !taken {
		n["anyOf"] = alternatives
		return
	}
	allOf, _ := n["allOf"].([]any)
	n["allOf"] = append(allOf, map[string]any{"anyOf": alternatives})
}
