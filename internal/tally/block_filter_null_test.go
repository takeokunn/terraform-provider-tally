package tally

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestBlockFilterNullableCondition(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(openAPISpec)
	if err != nil {
		t.Fatal(err)
	}
	condition := doc.Components.Schemas["SingleConditional"].Value
	valueSchema := condition.Properties["payload"].Value.Properties["value"].Value
	filtered, err := datasourceFilterSchema(valueSchema, nil, 0)
	if err != nil || filtered != nil {
		t.Fatalf("nullable value: %v, %v", filtered, err)
	}
	if _, err := datasourceFilterSchema(openapi3.NewStringSchema(), nil, 0); err == nil {
		t.Fatal("non-nullable value accepted")
	}
	filtered, err = datasourceFilterSchema(valueSchema, "example", 0)
	if err != nil || filtered != "example" {
		t.Fatalf("non-null value: %v, %v", filtered, err)
	}

	block := json.RawMessage(`{"uuid":"00000000-0000-4000-8000-000000000001","type":"CONDITIONAL_LOGIC","groupUuid":"00000000-0000-4000-8000-000000000001","groupType":"CONDITIONAL_LOGIC","payload":{"conditionals":[{"uuid":"00000000-0000-4000-8000-000000000002","type":"SINGLE","payload":{"field":{"uuid":"00000000-0000-4000-8000-000000000003","type":"INPUT_FIELD","questionType":"INPUT_TEXT","blockGroupUuid":"00000000-0000-4000-8000-000000000003","title":"Question"},"comparison":"IS_EMPTY","value":null}}],"actions":[],"logicalOperator":"AND"}}`)
	result, err := FilterBlock(block)
	if err != nil || !strings.Contains(string(result), `"value":null`) {
		t.Fatalf("conditional block: %s, %v", result, err)
	}
}
