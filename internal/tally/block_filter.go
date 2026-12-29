package tally

import (
	"bytes"
	"encoding/json"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
)

var datasourceBlockSchema struct {
	sync.Once
	schema   *openapi3.Schema
	verbatim *openapi3.Schema
	err      error
}

func FilterBlock(raw json.RawMessage) (json.RawMessage, error) {
	datasourceBlockSchema.Do(func() {
		doc, err := loadDocument()
		if err != nil {
			datasourceBlockSchema.err = err
			return
		}
		ref := doc.Components.Schemas["Block"]
		if ref == nil || ref.Value == nil {
			datasourceBlockSchema.err = &Error{Kind: Malformed}
			return
		}
		datasourceBlockSchema.schema = ref.Value
		mention := doc.Components.Schemas["Mention"]
		if mention == nil || mention.Value == nil || mention.Value.Properties["defaultValue"] == nil {
			datasourceBlockSchema.err = &Error{Kind: Malformed}
			return
		}
		datasourceBlockSchema.verbatim = mention.Value.Properties["defaultValue"].Value
	})
	if datasourceBlockSchema.err != nil {
		return nil, &Error{Kind: Malformed}
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&value) != nil {
		return nil, &Error{Kind: Malformed}
	}
	filtered, err := datasourceFilterSchema(datasourceBlockSchema.schema, value, 0)
	if err != nil {
		return nil, &Error{Kind: Malformed}
	}
	result, err := json.Marshal(filtered)
	if err != nil {
		return nil, &Error{Kind: Malformed}
	}
	return result, nil
}

func datasourceFilterSchema(schema *openapi3.Schema, value any, depth int) (any, error) {
	if schema == nil || depth > 128 {
		return nil, &Error{Kind: Malformed}
	}
	if schema == datasourceBlockSchema.verbatim {
		return value, nil
	}
	if value == nil {
		if schema.VisitJSON(nil) == nil {
			return nil, nil
		}
		return nil, &Error{Kind: Malformed}
	}
	for _, variants := range []openapi3.SchemaRefs{schema.OneOf, schema.AnyOf} {
		if len(variants) == 0 {
			continue
		}
		for _, ref := range variants {
			if ref.Value != nil && ref.Value.VisitJSON(value) == nil {
				return datasourceFilterSchema(ref.Value, value, depth+1)
			}
		}
		return nil, &Error{Kind: Malformed}
	}
	switch v := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, ref := range schema.Properties {
			item, present := v[key]
			if !present {
				continue
			}
			filtered, err := datasourceFilterSchema(ref.Value, item, depth+1)
			if err != nil {
				return nil, err
			}
			out[key] = filtered
		}
		for _, ref := range schema.AllOf {
			filtered, err := datasourceFilterSchema(ref.Value, value, depth+1)
			if err != nil {
				return nil, err
			}
			fields, ok := filtered.(map[string]any)
			if !ok {
				return nil, &Error{Kind: Malformed}
			}
			for key, item := range fields {
				out[key] = item
			}
		}
		if ref := schema.AdditionalProperties.Schema; ref != nil && ref.Value != nil {
			for key, item := range v {
				if _, known := schema.Properties[key]; known {
					continue
				}
				filtered, err := datasourceFilterSchema(ref.Value, item, depth+1)
				if err != nil {
					return nil, err
				}
				out[key] = filtered
			}
		}
		return out, nil
	case []any:
		if schema.Items == nil || schema.Items.Value == nil {
			return nil, &Error{Kind: Malformed}
		}
		out := make([]any, 0, len(v))
		for _, item := range v {
			filtered, err := datasourceFilterSchema(schema.Items.Value, item, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, filtered)
		}
		return out, nil
	default:
		return value, nil
	}
}
