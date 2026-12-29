package provider

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type datasourceField struct {
	key    string
	kind   string
	fields map[string]datasourceField
	// unordered lists have no meaningful order and are sorted by identifier.
	unordered bool
}

func datasourceSet(key, kind string, fields map[string]datasourceField) datasourceField {
	return datasourceField{key: key, kind: kind, fields: fields, unordered: true}
}
func datasourceSorted(list []any) []any {
	identity := func(v any) string {
		if object, ok := v.(map[string]any); ok {
			v = object["id"]
		}
		id, _ := v.(string)
		return id
	}
	sorted := slices.Clone(list)
	slices.SortStableFunc(sorted, func(a, b any) int { return strings.Compare(identity(a), identity(b)) })
	return sorted
}
func datasourceFields(kind string, names ...string) map[string]datasourceField {
	out := make(map[string]datasourceField, len(names)/2)
	for i := 0; i < len(names); i += 2 {
		out[names[i]] = datasourceField{key: names[i+1], kind: kind}
	}
	return out
}
func datasourceMerge(groups ...map[string]datasourceField) map[string]datasourceField {
	out := map[string]datasourceField{}
	for _, group := range groups {
		for name, field := range group {
			out[name] = field
		}
	}
	return out
}
func datasourceObject(key, kind string, fields map[string]datasourceField) datasourceField {
	return datasourceField{key: key, kind: kind, fields: fields}
}

var datasourceUserFields = datasourceFields("string", "id", "id", "first_name", "firstName", "last_name", "lastName", "full_name", "fullName", "email", "email", "organization_id", "organizationId")
var datasourceInviteFields = datasourceFields("string", "id", "id", "organization_id", "organizationId", "email", "email", "created_at", "createdAt", "updated_at", "updatedAt")
var datasourceWorkspaceInviteFields = datasourceMerge(datasourceFields("string", "id", "id", "email", "email"), map[string]datasourceField{"workspace_ids": datasourceSet("workspaceIds", "strings", nil)})
var datasourceFolderFields = datasourceFields("string", "id", "id", "name", "name", "workspace_id", "workspaceId", "parent_id", "parentId", "created_by_user_id", "createdByUserId", "created_at", "createdAt", "updated_at", "updatedAt")
var datasourceWorkspaceFields = datasourceMerge(datasourceFields("string", "id", "id", "name", "name", "created_by_user_id", "createdByUserId", "created_at", "createdAt", "updated_at", "updatedAt"), datasourceFields("number", "index", "index"), map[string]datasourceField{"members": datasourceSet("members", "objects", datasourceUserFields), "invites": datasourceSet("invites", "objects", datasourceWorkspaceInviteFields), "folders": datasourceSet("folders", "objects", datasourceFolderFields)})
var datasourceFormFields = datasourceMerge(datasourceFields("string", "id", "id", "name", "name", "workspace_id", "workspaceId", "status", "status", "created_at", "createdAt", "updated_at", "updatedAt"), datasourceFields("number", "number_of_submissions", "numberOfSubmissions"), datasourceFields("bool", "is_closed", "isClosed"), map[string]datasourceField{"payments": datasourceObject("payments", "objects", datasourceMerge(datasourceFields("number", "amount", "amount"), datasourceFields("string", "currency", "currency")))})
var datasourceQuestionFields = datasourceFields("string", "id", "id", "type", "type", "title", "title")
var datasourceFormQuestionFields = datasourceMerge(datasourceQuestionFields, datasourceFields("string", "form_id", "formId", "created_at", "createdAt", "updated_at", "updatedAt"), datasourceFields("bool", "is_deleted", "isDeleted", "is_title_modified_by_user", "isTitleModifiedByUser"), datasourceFields("number", "number_of_responses", "numberOfResponses"), map[string]datasourceField{"fields": datasourceObject("fields", "objects", datasourceFields("string", "uuid", "uuid", "type", "type", "block_group_uuid", "blockGroupUuid", "title", "title"))})
var datasourceSubmissionFields = datasourceMerge(datasourceFields("string", "id", "id", "form_id", "formId", "submitted_at", "submittedAt"), datasourceFields("bool", "is_completed", "isCompleted"))
var datasourceWebhookFields = datasourceMerge(datasourceFields("string", "id", "id", "form_id", "formId", "url", "url", "created_at", "createdAt", "updated_at", "updatedAt", "last_synced_at", "lastSyncedAt"), datasourceFields("bool", "is_enabled", "isEnabled"), map[string]datasourceField{"event_types": {key: "eventTypes", kind: "strings"}})
var datasourceEventFields = datasourceMerge(datasourceFields("string", "id", "id", "webhook_id", "webhookId", "created_at", "createdAt", "event_type", "eventType", "delivery_status", "deliveryStatus"), datasourceFields("number", "status_code", "statusCode"))

func datasourceOutputFields(spec datasourceSpec) map[string]datasourceField {
	if spec.name == "form_blocks" {
		return map[string]datasourceField{"name": {key: "name", kind: "string"}, "blocks": {key: "blocks", kind: "jsons"}}
	}
	switch spec.op {
	case tally.GetMe:
		return map[string]datasourceField{"user": datasourceObject("$", "object", datasourceUserFields)}
	case tally.ListOrganizationUsers:
		return map[string]datasourceField{"users": datasourceObject("$", "objects", datasourceUserFields)}
	case tally.ListInvites:
		return map[string]datasourceField{"invites": datasourceObject("$", "objects", datasourceInviteFields)}
	case tally.ListWorkspaces:
		return map[string]datasourceField{"workspaces": datasourceObject("$", "objects", datasourceWorkspaceFields)}
	case tally.GetWorkspace:
		return map[string]datasourceField{"workspace": datasourceObject("$", "object", datasourceWorkspaceFields)}
	case tally.ListFolders:
		return map[string]datasourceField{"folders": datasourceObject("$", "objects", datasourceFolderFields)}
	case tally.ListForms:
		return map[string]datasourceField{"forms": datasourceObject("$", "objects", datasourceFormFields)}
	case tally.ListQuestions:
		return map[string]datasourceField{"questions": datasourceObject("questions", "objects", datasourceFormQuestionFields), "has_responses": {key: "hasResponses", kind: "bool"}}
	case tally.ListSubmissions:
		return map[string]datasourceField{"submissions": datasourceObject("$", "objects", datasourceSubmissionFields)}
	case tally.GetSubmission:
		return map[string]datasourceField{"submission": datasourceObject("submission", "object", datasourceSubmissionFields)}
	case tally.ListWebhooks:
		return map[string]datasourceField{"webhooks": datasourceObject("$", "objects", datasourceWebhookFields)}
	case tally.ListWebhookEvents:
		return map[string]datasourceField{"events": datasourceObject("$", "objects", datasourceEventFields)}
	case tally.GetMetrics:
		return datasourceFields("number", "visits", "visits", "visit_duration", "visitDuration", "submissions", "submissions", "unique_respondents", "uniqueRespondents", "total_views", "totalViews", "starts", "starts", "completions", "completions", "completion_duration", "completionDuration", "completion_rate", "completionRate")
	case tally.GetVisits:
		return map[string]datasourceField{"interval": {key: "interval", kind: "number"}, "data": datasourceObject("data", "map_objects", datasourceFields("number", "total_visits", "totalVisits"))}
	case tally.GetSubmissionAnalytics:
		return map[string]datasourceField{"interval": {key: "interval", kind: "number"}, "data": datasourceObject("data", "map_objects", datasourceFields("number", "completed", "completed", "partial", "partial"))}
	case tally.GetDimensions:
		return datasourceFields("map_number", "source", "source", "browser", "browser", "os", "os", "device", "device", "country", "country", "city", "city", "language", "language")
	case tally.GetDropOff:
		stats := datasourceFields("number", "total_visitors", "totalVisitors", "form_starts", "formStarts", "form_completes", "formCompletes", "completion_rate", "completionRate", "completion_time_in_seconds", "completionTimeInSeconds", "visit_duration_in_seconds", "visitDurationInSeconds")
		item := datasourceMerge(datasourceFields("string", "block_group_uuid", "blockGroupUuid", "title", "title", "type", "type"), datasourceFields("number", "views", "views", "started_views", "startedViews", "answers", "answers", "drops", "drops", "answer_rate", "answerRate", "drop_rate", "dropRate"), datasourceFields("bool", "is_required", "isRequired"))
		return map[string]datasourceField{"stats": datasourceObject("stats", "object", stats), "data": datasourceObject("data", "objects", item), "data_available_since": {key: "dataAvailableSince", kind: "string"}, "should_show_data_cutoff_notice": {key: "shouldShowDataCutoffNotice", kind: "bool"}, "has_conditional_logic": {key: "hasConditionalLogic", kind: "bool"}}
	}
	return nil
}

func datasourceFieldType(field datasourceField) attr.Type {
	switch field.kind {
	case "string":
		return types.StringType
	case "number":
		return types.Float64Type
	case "bool":
		return types.BoolType
	case "strings", "jsons":
		return types.ListType{ElemType: types.StringType}
	case "map_number":
		return types.MapType{ElemType: types.Float64Type}
	case "object", "objects", "map_objects":
		fields := map[string]attr.Type{}
		for name, child := range field.fields {
			fields[name] = datasourceFieldType(child)
		}
		object := types.ObjectType{AttrTypes: fields}
		if field.kind == "objects" {
			return types.ListType{ElemType: object}
		}
		if field.kind == "map_objects" {
			return types.MapType{ElemType: object}
		}
		return object
	}
	panic("invalid data source field")
}

func datasourceAttribute(field datasourceField) schema.Attribute {
	switch field.kind {
	case "string":
		return schema.StringAttribute{Computed: true}
	case "number":
		return schema.Float64Attribute{Computed: true}
	case "bool":
		return schema.BoolAttribute{Computed: true}
	case "strings", "jsons", "objects":
		return schema.ListAttribute{Computed: true, ElementType: datasourceFieldType(field).(types.ListType).ElemType}
	case "map_number", "map_objects":
		return schema.MapAttribute{Computed: true, ElementType: datasourceFieldType(field).(types.MapType).ElemType}
	case "object":
		return schema.ObjectAttribute{Computed: true, AttributeTypes: datasourceFieldType(field).(types.ObjectType).AttrTypes}
	}
	panic("invalid data source field")
}

func datasourceValue(field datasourceField, value any) (attr.Value, error) {
	invalid := errors.New("invalid response field")
	switch field.kind {
	case "string":
		if value == nil {
			return types.StringNull(), nil
		}
		v, ok := value.(string)
		if !ok {
			return nil, invalid
		}
		return types.StringValue(v), nil
	case "number":
		if value == nil {
			return types.Float64Null(), nil
		}
		v, ok := value.(float64)
		if !ok {
			return nil, invalid
		}
		return types.Float64Value(v), nil
	case "bool":
		if value == nil {
			return types.BoolNull(), nil
		}
		v, ok := value.(bool)
		if !ok {
			return nil, invalid
		}
		return types.BoolValue(v), nil
	case "object":
		objectType := datasourceFieldType(field).(types.ObjectType)
		if value == nil {
			return types.ObjectNull(objectType.AttrTypes), nil
		}
		object, ok := value.(map[string]any)
		if !ok {
			return nil, invalid
		}
		values := map[string]attr.Value{}
		for name, child := range field.fields {
			v, err := datasourceValue(child, object[child.key])
			if err != nil {
				return nil, err
			}
			values[name] = v
		}
		result, diags := types.ObjectValue(objectType.AttrTypes, values)
		if diags.HasError() {
			return nil, invalid
		}
		return result, nil
	case "objects", "strings", "jsons":
		listType := datasourceFieldType(field).(types.ListType)
		if value == nil {
			return types.ListNull(listType.ElemType), nil
		}
		list, ok := value.([]any)
		if !ok {
			return nil, invalid
		}
		if field.unordered {
			list = datasourceSorted(list)
		}
		values := make([]attr.Value, 0, len(list))
		for _, item := range list {
			if field.kind == "jsons" {
				raw, err := json.Marshal(item)
				if err != nil {
					return nil, invalid
				}
				filtered, err := tally.FilterBlock(raw)
				if err != nil {
					return nil, invalid
				}
				values = append(values, types.StringValue(string(filtered)))
				continue
			}
			child := datasourceField{kind: "string"}
			if field.kind == "objects" {
				child = datasourceField{kind: "object", fields: field.fields}
			}
			v, err := datasourceValue(child, item)
			if err != nil {
				return nil, err
			}
			values = append(values, v)
		}
		result, diags := types.ListValue(listType.ElemType, values)
		if diags.HasError() {
			return nil, invalid
		}
		return result, nil
	case "map_number", "map_objects":
		mapType := datasourceFieldType(field).(types.MapType)
		if value == nil {
			return types.MapNull(mapType.ElemType), nil
		}
		m, ok := value.(map[string]any)
		if !ok {
			return nil, invalid
		}
		values := map[string]attr.Value{}
		for key, item := range m {
			child := datasourceField{kind: "number"}
			if field.kind == "map_objects" {
				child = datasourceField{kind: "object", fields: field.fields}
			}
			v, err := datasourceValue(child, item)
			if err != nil {
				return nil, err
			}
			values[key] = v
		}
		result, diags := types.MapValue(mapType.ElemType, values)
		if diags.HasError() {
			return nil, invalid
		}
		return result, nil
	}
	return nil, invalid
}
