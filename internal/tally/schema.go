package tally

import (
	"context"
	_ "embed"
	"encoding/json"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
)

// The source OpenAPI document has SHA-256 0e3598e784ff8c72c8c8cd8d848b5edfba05d44a12aabea5cdb2cf12b390ad4b.
//
//go:embed openapi.json
var openAPISpec []byte

var schemas struct {
	sync.Once
	byOperation map[Operation]*openapi3.Schema
	err         error
}

// loadDocument parses the bundled API document. The validator does not enforce the uuid format,
// so a utility identifier would match both branches of a field reference's oneOf.
func loadDocument() (*openapi3.T, error) {
	doc, err := openapi3.NewLoader().LoadFromData(openAPISpec)
	if err != nil {
		return nil, err
	}
	field, utility := doc.Components.Schemas["Field"], doc.Components.Schemas["UtilityUuid"]
	if field == nil || field.Value == nil || utility == nil {
		return nil, &Error{Kind: Invalid}
	}
	for _, name := range []string{"uuid", "blockGroupUuid"} {
		property := field.Value.Properties[name]
		if property == nil || property.Value == nil || len(property.Value.OneOf) != 2 || property.Value.OneOf[0].Value == nil || property.Value.OneOf[0].Value.Format != "uuid" {
			return nil, &Error{Kind: Invalid}
		}
		property.Value.OneOf[0].Value.Not = utility
	}
	return doc, nil
}

// ValidateRequestBody checks a request body against the bundled API schema.
func ValidateRequestBody(op Operation, body any) bool {
	if _, ok := operations[op]; !ok || operations[op].excluded || body == nil {
		return false
	}
	encoded, err := json.Marshal(body)
	return err == nil && validBody(op, encoded)
}

func validBody(opName Operation, body []byte) bool {
	schemas.Do(func() {
		doc, err := loadDocument()
		if err != nil {
			schemas.err = err
			return
		}
		settings := doc.Components.Schemas["FormSettings"]
		if settings == nil || settings.Value == nil || settings.Value.Properties["styles"] == nil {
			schemas.err = &Error{Kind: Invalid}
			return
		}
		settings.Value.Properties["styles"].Value = openapi3.NewOneOfSchema(openapi3.NewStringSchema(), openapi3.NewObjectSchema()).WithNullable()
		schemas.byOperation = make(map[Operation]*openapi3.Schema)
		for name, entry := range operations {
			if entry.excluded {
				continue
			}
			path := doc.Paths.Find(entry.path)
			if path == nil {
				schemas.err = &Error{Kind: Invalid}
				return
			}
			operation := path.GetOperation(entry.method)
			if operation == nil {
				schemas.err = &Error{Kind: Invalid}
				return
			}
			if operation.RequestBody == nil {
				continue
			}
			if operation.RequestBody.Value == nil {
				schemas.err = &Error{Kind: Invalid}
				return
			}
			media := operation.RequestBody.Value.Content.Get("application/json")
			if media == nil || media.Schema == nil || media.Schema.Value == nil {
				schemas.err = &Error{Kind: Invalid}
				return
			}
			schema := media.Schema.Value
			if err := schema.Validate(context.Background(), openapi3.AllowExtraSiblingFields("description")); err != nil {
				schemas.err = err
				return
			}
			schemas.byOperation[name] = schema
		}
	})
	if schemas.err != nil {
		return false
	}
	schema, required := schemas.byOperation[opName]
	if !required {
		return len(body) == 0
	}
	if len(body) == 0 {
		return false
	}
	var value any
	if json.Unmarshal(body, &value) != nil {
		return false
	}
	return schema.VisitJSON(value) == nil
}
