package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type datasourceSpec struct {
	name      string
	op        tally.Operation
	ids       map[string]string
	queries   map[string]string
	paginated bool
	key       string
}

type datasourceReader struct {
	spec   datasourceSpec
	client *tally.Client
}

func datasourceNew(name string, op tally.Operation, ids, queries map[string]string, paginated bool, key string) datasource.DataSource {
	return &datasourceReader{spec: datasourceSpec{name, op, ids, queries, paginated, key}}
}

func NewMeDataSource() datasource.DataSource {
	return datasourceNew("me", tally.GetMe, nil, nil, false, "")
}
func NewOrganizationUsersDataSource() datasource.DataSource {
	return datasourceNew("organization_users", tally.ListOrganizationUsers, map[string]string{"organization_id": "organizationId"}, nil, false, "")
}
func NewInvitesDataSource() datasource.DataSource {
	return datasourceNew("invites", tally.ListInvites, map[string]string{"organization_id": "organizationId"}, nil, false, "")
}
func NewWorkspacesDataSource() datasource.DataSource {
	return datasourceNew("workspaces", tally.ListWorkspaces, nil, map[string]string{"page": "page"}, true, "items")
}
func NewWorkspaceDataSource() datasource.DataSource {
	return datasourceNew("workspace", tally.GetWorkspace, map[string]string{"workspace_id": "workspaceId"}, nil, false, "")
}
func NewFoldersDataSource() datasource.DataSource {
	return datasourceNew("folders", tally.ListFolders, map[string]string{"workspace_id": "workspaceId"}, nil, false, "")
}
func NewFormsDataSource() datasource.DataSource {
	return datasourceNew("forms", tally.ListForms, nil, map[string]string{"page": "page", "limit": "limit", "workspace_ids": "workspaceIds"}, true, "items")
}
func NewFormBlocksDataSource() datasource.DataSource {
	return datasourceNew("form_blocks", tally.GetForm, map[string]string{"form_id": "formId"}, nil, false, "")
}
func NewFormQuestionsDataSource() datasource.DataSource {
	return datasourceNew("form_questions", tally.ListQuestions, map[string]string{"form_id": "formId"}, nil, false, "")
}
func NewSubmissionsDataSource() datasource.DataSource {
	return datasourceNew("submissions", tally.ListSubmissions, map[string]string{"form_id": "formId"}, map[string]string{"page": "page", "limit": "limit", "filter": "filter", "start_date": "startDate", "end_date": "endDate", "after_id": "afterId"}, true, "submissions")
}
func NewSubmissionDataSource() datasource.DataSource {
	return datasourceNew("submission", tally.GetSubmission, map[string]string{"form_id": "formId", "submission_id": "submissionId"}, nil, false, "")
}
func NewAnalyticsMetricsDataSource() datasource.DataSource {
	return datasourceNew("analytics_metrics", tally.GetMetrics, map[string]string{"form_id": "formId"}, map[string]string{"period": "period"}, false, "")
}
func NewAnalyticsVisitsDataSource() datasource.DataSource {
	return datasourceNew("analytics_visits", tally.GetVisits, map[string]string{"form_id": "formId"}, map[string]string{"period": "period"}, false, "")
}
func NewAnalyticsSubmissionsDataSource() datasource.DataSource {
	return datasourceNew("analytics_submissions", tally.GetSubmissionAnalytics, map[string]string{"form_id": "formId"}, map[string]string{"period": "period"}, false, "")
}
func NewAnalyticsDimensionsDataSource() datasource.DataSource {
	return datasourceNew("analytics_dimensions", tally.GetDimensions, map[string]string{"form_id": "formId"}, map[string]string{"period": "period"}, false, "")
}
func NewAnalyticsDropOffDataSource() datasource.DataSource {
	return datasourceNew("analytics_drop_off", tally.GetDropOff, map[string]string{"form_id": "formId"}, map[string]string{"period": "period"}, false, "")
}
func NewWebhooksDataSource() datasource.DataSource {
	return datasourceNew("webhooks", tally.ListWebhooks, nil, map[string]string{"page": "page", "limit": "limit", "form_id": "formId"}, true, "webhooks")
}
func NewWebhookEventsDataSource() datasource.DataSource {
	return datasourceNew("webhook_events", tally.ListWebhookEvents, map[string]string{"webhook_id": "webhookId"}, map[string]string{"page": "page"}, true, "events")
}

func (d *datasourceReader) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.spec.name
}
func (d *datasourceReader) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := map[string]schema.Attribute{}
	for name, field := range datasourceOutputFields(d.spec) {
		attributes[name] = datasourceAttribute(field)
	}
	if d.spec.paginated && d.spec.op != tally.ListSubmissions {
		attributes["result_page"] = schema.Int64Attribute{Computed: true}
		attributes["page_size"] = schema.Int64Attribute{Computed: true}
		attributes["total_count"] = schema.Int64Attribute{Computed: true}
		attributes["has_more"] = schema.BoolAttribute{Computed: true}
	}
	for name := range d.spec.ids {
		attributes[name] = schema.StringAttribute{Required: true}
	}
	for name := range d.spec.queries {
		switch name {
		case "page", "limit":
			attributes[name] = schema.Int64Attribute{Optional: true}
		case "workspace_ids":
			attributes[name] = schema.ListAttribute{Optional: true, ElementType: types.StringType}
		case "period":
			attributes[name] = schema.StringAttribute{Required: true}
		default:
			attributes[name] = schema.StringAttribute{Optional: true}
		}
	}
	resp.Schema = schema.Schema{Attributes: attributes}
}
func (d *datasourceReader) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*tally.Client)
	if !ok || client == nil {
		resp.Diagnostics.AddError("Invalid client", "Unexpected provider data.")
		return
	}
	d.client = client
}

// datasourceParents names the item field that identifies the parent and the values the request allows.
func datasourceParents(request tally.Request) (string, []string) {
	switch request.Operation {
	case tally.ListOrganizationUsers, tally.ListInvites:
		return "organizationId", []string{request.IDs["organizationId"]}
	case tally.ListFolders:
		return "workspaceId", []string{request.IDs["workspaceId"]}
	case tally.ListForms:
		return "workspaceId", request.Query["workspaceIds"]
	case tally.ListSubmissions:
		return "formId", []string{request.IDs["formId"]}
	case tally.ListWebhooks:
		return "formId", request.Query["formId"]
	case tally.ListWebhookEvents:
		return "webhookId", []string{request.IDs["webhookId"]}
	}
	return "", nil
}

// datasourcePageMatchesTotal assumes every earlier page was full.
func datasourcePageMatchesTotal(page, limit, count, total int, more bool) bool {
	if page-1 > total/limit {
		return count == 0 && !more
	}
	offset := (page - 1) * limit
	switch {
	case more:
		return count > 0 && total > offset+count
	case count == 0:
		return total <= offset
	default:
		return total == offset+count
	}
}

func (d *datasourceReader) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Unable to read", "Provider was not configured.")
		return
	}
	request := tally.Request{Operation: d.spec.op, IDs: map[string]string{}, Query: url.Values{}}
	values := map[string]attr.Value{}
	for name, parameter := range d.spec.ids {
		var value types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &value)...)
		values[name] = value
		if value.IsNull() || value.IsUnknown() {
			resp.Diagnostics.AddError("Invalid input", fmt.Sprintf("%s must be known.", name))
			return
		}
		request.IDs[parameter] = value.ValueString()
	}
	for name, parameter := range d.spec.queries {
		switch name {
		case "page", "limit":
			var value types.Int64
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &value)...)
			values[name] = value
			if value.IsUnknown() {
				resp.Diagnostics.AddError("Invalid input", fmt.Sprintf("%s must be known.", name))
				return
			}
			if !value.IsNull() {
				request.Query.Set(parameter, strconv.FormatInt(value.ValueInt64(), 10))
			}
		case "workspace_ids":
			var value types.List
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &value)...)
			values[name] = value
			if value.IsUnknown() {
				resp.Diagnostics.AddError("Invalid input", fmt.Sprintf("%s must be known.", name))
				return
			}
			if !value.IsNull() {
				if len(value.Elements()) == 0 {
					resp.Diagnostics.AddError("Invalid input", fmt.Sprintf("%s must not be empty; omit it to read all forms.", name))
					return
				}
				var values []string
				resp.Diagnostics.Append(value.ElementsAs(ctx, &values, false)...)
				request.Query[parameter] = values
			}
		default:
			var value types.String
			resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &value)...)
			values[name] = value
			if value.IsUnknown() || (name == "period" && value.IsNull()) {
				resp.Diagnostics.AddError("Invalid input", fmt.Sprintf("%s must be known.", name))
				return
			}
			if !value.IsNull() {
				request.Query.Set(parameter, value.ValueString())
			}
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	var result, metadata json.RawMessage
	if d.spec.paginated && request.Query.Get("page") == "" {
		items, first, err := d.client.ListWithMetadata(ctx, request)
		if err != nil {
			resp.Diagnostics.AddError("Unable to read", err.Error())
			return
		}
		metadata = first
		result, err = json.Marshal(items)
		if err != nil {
			resp.Diagnostics.AddError("Unable to read", "Unable to encode response.")
			return
		}
	} else {
		if err := d.client.Do(ctx, request, &result); err != nil {
			resp.Diagnostics.AddError("Unable to read", err.Error())
			return
		}
		if d.spec.paginated {
			metadata = result
			var wrapper map[string]json.RawMessage
			if json.Unmarshal(result, &wrapper) != nil || len(wrapper[d.spec.key]) == 0 {
				resp.Diagnostics.AddError("Invalid response", "The requested page has no item array.")
				return
			}
			result = wrapper[d.spec.key]
			var items []json.RawMessage
			if json.Unmarshal(result, &items) != nil || items == nil {
				resp.Diagnostics.AddError("Invalid response", "The requested page has no item array.")
				return
			}
			var page struct {
				Page    *int  `json:"page"`
				Limit   *int  `json:"limit"`
				HasMore *bool `json:"hasMore"`
			}
			data, err := json.Marshal(wrapper)
			if err != nil || json.Unmarshal(data, &page) != nil || page.Page == nil || page.Limit == nil || page.HasMore == nil || strconv.Itoa(*page.Page) != request.Query.Get("page") || *page.Limit < 1 || len(items) > *page.Limit {
				resp.Diagnostics.AddError("Invalid response", "The requested page has invalid pagination metadata.")
				return
			}
			var total *int
			switch d.spec.op {
			case tally.ListForms, tally.ListWorkspaces:
				_ = json.Unmarshal(wrapper["total"], &total)
			case tally.ListWebhooks:
				_ = json.Unmarshal(wrapper["totalCount"], &total)
			case tally.ListWebhookEvents:
				_ = json.Unmarshal(wrapper["totalNumberOfEvents"], &total)
			case tally.ListSubmissions:
				var totals map[string]*int
				_ = json.Unmarshal(wrapper["totalNumberOfSubmissionsPerFilter"], &totals)
				filter := request.Query.Get("filter")
				if filter == "" {
					filter = "all"
				}
				total = totals[filter]
			}
			if total == nil || *total < len(items) || *total < 0 {
				resp.Diagnostics.AddError("Invalid response", "The requested page has inconsistent totals.")
				return
			}
			seen := make(map[string]bool, len(items))
			for _, item := range items {
				var identity struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(item, &identity) != nil || identity.ID == "" || seen[identity.ID] {
					resp.Diagnostics.AddError("Invalid response", "Item IDs must be present and unique.")
					return
				}
				seen[identity.ID] = true
			}
			if *page.HasMore && (len(items) == 0 || len(items) >= *total) {
				resp.Diagnostics.AddError("Invalid response", "The requested page has inconsistent totals.")
				return
			}
			filtered := request.Query.Get("afterId") != "" || request.Query.Get("startDate") != "" || request.Query.Get("endDate") != ""
			if !filtered && !datasourcePageMatchesTotal(*page.Page, *page.Limit, len(items), *total, *page.HasMore) {
				resp.Diagnostics.AddError("Invalid response", "The requested page has inconsistent totals.")
				return
			}
		}
	}
	if d.spec.op == tally.GetMe {
		var object struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(result, &object) != nil || object.ID == "" {
			resp.Diagnostics.AddError("Invalid response", "User ID is missing.")
			return
		}
	}
	if d.spec.op == tally.GetWorkspace {
		var object struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(result, &object) != nil || object.ID != request.IDs["workspaceId"] {
			resp.Diagnostics.AddError("Invalid response", "Workspace ID does not match.")
			return
		}
	}
	if d.spec.name == "form_blocks" {
		var object struct {
			ID     string            `json:"id"`
			Blocks []json.RawMessage `json:"blocks"`
		}
		if json.Unmarshal(result, &object) != nil || object.ID != request.IDs["formId"] || object.Blocks == nil {
			resp.Diagnostics.AddError("Invalid response", "Form ID or blocks are invalid.")
			return
		}
	}
	if d.spec.op == tally.ListQuestions {
		var object struct {
			Questions []struct {
				ID     string `json:"id"`
				FormID string `json:"formId"`
			} `json:"questions"`
		}
		if json.Unmarshal(result, &object) != nil || object.Questions == nil {
			resp.Diagnostics.AddError("Invalid response", "Questions are missing.")
			return
		}
		seen := map[string]bool{}
		for _, question := range object.Questions {
			if question.ID == "" || seen[question.ID] || (question.FormID != "" && question.FormID != request.IDs["formId"]) {
				resp.Diagnostics.AddError("Invalid response", "Question identity is invalid.")
				return
			}
			seen[question.ID] = true
		}
	}
	switch d.spec.op {
	case tally.GetMetrics, tally.GetVisits, tally.GetSubmissionAnalytics, tally.GetDimensions, tally.GetDropOff:
		if !bytes.Equal(bytes.TrimSpace(result), []byte("null")) {
			var object map[string]json.RawMessage
			if json.Unmarshal(result, &object) != nil || object == nil {
				resp.Diagnostics.AddError("Invalid response", "Expected an analytics object.")
				return
			}
		}
	}
	if d.spec.op == tally.GetSubmission {
		var object struct {
			Submission struct {
				ID     string `json:"id"`
				FormID string `json:"formId"`
			} `json:"submission"`
		}
		if json.Unmarshal(result, &object) != nil || object.Submission.ID != request.IDs["submissionId"] || (object.Submission.FormID != "" && object.Submission.FormID != request.IDs["formId"]) {
			resp.Diagnostics.AddError("Invalid response", "Submission ID does not match.")
			return
		}
	}
	if key, parents := datasourceParents(request); len(parents) > 0 {
		var items []map[string]json.RawMessage
		if json.Unmarshal(result, &items) != nil || items == nil {
			resp.Diagnostics.AddError("Invalid response", "Expected an item array.")
			return
		}
		for _, item := range items {
			var parent string
			raw, present := item[key]
			if (d.spec.op == tally.ListForms && !present) || (present && (json.Unmarshal(raw, &parent) != nil || (d.spec.op == tally.ListForms && parent == "") || (parent != "" && !slices.Contains(parents, parent)))) {
				resp.Diagnostics.AddError("Invalid response", "Item parent ID does not match.")
				return
			}
		}
	}
	switch d.spec.op {
	case tally.ListOrganizationUsers, tally.ListInvites, tally.ListWorkspaces, tally.ListFolders, tally.ListForms, tally.ListWebhooks:
		var items []struct {
			ID string `json:"id"`
		}
		var raw []json.RawMessage
		if json.Unmarshal(result, &items) != nil || json.Unmarshal(result, &raw) != nil || items == nil || raw == nil {
			resp.Diagnostics.AddError("Invalid response", "Expected an array of identified items.")
			return
		}
		identities := make(map[string]bool, len(items))
		for _, item := range items {
			if item.ID == "" || identities[item.ID] {
				resp.Diagnostics.AddError("Invalid response", "Item IDs must be present and unique.")
				return
			}
			identities[item.ID] = true
		}
		sort.Slice(raw, func(i, j int) bool {
			var a, b struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(raw[i], &a)
			_ = json.Unmarshal(raw[j], &b)
			return a.ID < b.ID
		})
		var err error
		result, err = json.Marshal(raw)
		if err != nil {
			resp.Diagnostics.AddError("Invalid response", "Unable to encode items.")
			return
		}
	}
	var decoded any
	decoder := json.NewDecoder(bytes.NewReader(result))
	if d.spec.name == "form_blocks" {
		decoder.UseNumber()
	}
	if !json.Valid(result) || decoder.Decode(&decoded) != nil {
		resp.Diagnostics.AddError("Invalid response", "Unable to decode response.")
		return
	}
	object, _ := decoded.(map[string]any)
	var meta map[string]any
	if metadata != nil && json.Unmarshal(metadata, &meta) != nil {
		resp.Diagnostics.AddError("Invalid response", "Unable to decode metadata.")
		return
	}
	for name, field := range datasourceOutputFields(d.spec) {
		var raw any
		switch field.key {
		case "$":
			raw = decoded
		default:
			raw = object[field.key]
		}
		value, err := datasourceValue(field, raw)
		if err != nil {
			resp.Diagnostics.AddError("Invalid response", "Response contains an invalid field type.")
			return
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
	if d.spec.paginated && d.spec.op != tally.ListSubmissions {
		if request.Query.Get("page") == "" {
			items, _ := decoded.([]any)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("result_page"), types.Int64Null())...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("page_size"), types.Int64Null())...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("total_count"), types.Int64Value(int64(len(items))))...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("has_more"), types.BoolValue(false))...)
		} else {
			var total float64
			switch d.spec.op {
			case tally.ListForms, tally.ListWorkspaces:
				total, _ = meta["total"].(float64)
			case tally.ListWebhooks:
				total, _ = meta["totalCount"].(float64)
			case tally.ListWebhookEvents:
				total, _ = meta["totalNumberOfEvents"].(float64)
			}
			page, _ := meta["page"].(float64)
			limit, _ := meta["limit"].(float64)
			more, _ := meta["hasMore"].(bool)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("result_page"), types.Int64Value(int64(page)))...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("page_size"), types.Int64Value(int64(limit)))...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("total_count"), types.Int64Value(int64(total)))...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("has_more"), types.BoolValue(more))...)
		}
	}
	for name, value := range values {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), value)...)
	}
}
