package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type formResourceJSONType struct{ basetypes.StringType }

func (t formResourceJSONType) Equal(other attr.Type) bool {
	_, ok := other.(formResourceJSONType)
	return ok
}
func (t formResourceJSONType) String() string                       { return "formResourceJSONType" }
func (t formResourceJSONType) ValueType(context.Context) attr.Value { return formResourceJSONValue{} }
func (t formResourceJSONType) ValueFromString(_ context.Context, v basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return formResourceJSONValue{StringValue: v}, nil
}
func (t formResourceJSONType) ValueFromTerraform(ctx context.Context, v tftypes.Value) (attr.Value, error) {
	value, err := t.StringType.ValueFromTerraform(ctx, v)
	if err != nil {
		return nil, err
	}
	s, ok := value.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected JSON value type %T", value)
	}
	return formResourceJSONValue{StringValue: s}, nil
}

type formResourceJSONValue struct{ basetypes.StringValue }

func (v formResourceJSONValue) Type(context.Context) attr.Type { return formResourceJSONType{} }
func (v formResourceJSONValue) Equal(other attr.Value) bool {
	o, ok := other.(formResourceJSONValue)
	return ok && v.StringValue.Equal(o.StringValue)
}
func (v formResourceJSONValue) StringSemanticEquals(_ context.Context, other basetypes.StringValuable) (bool, diag.Diagnostics) {
	o, ok := other.(formResourceJSONValue)
	if !ok {
		return false, nil
	}
	return formResourceJSONEqual(v.ValueString(), o.ValueString()), nil
}
func formResourceJSONEqual(a, b string) bool {
	var av, bv any
	if formResourceDecode(a, &av) != nil || formResourceDecode(b, &bv) != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}
func formResourceDecode(s string, out any) error {
	if !json.Valid([]byte(s)) {
		return fmt.Errorf("invalid JSON")
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	return d.Decode(out)
}
func formResourceJSON(s string) formResourceJSONValue {
	return formResourceJSONValue{StringValue: basetypes.NewStringValue(s)}
}
