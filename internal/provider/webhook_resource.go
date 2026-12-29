package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type webhookResource struct{ client *tally.Client }

type webhookResourceModel struct {
	ID             types.String `tfsdk:"id"`
	FormID         types.String `tfsdk:"form_id"`
	URL            types.String `tfsdk:"url"`
	Events         types.Set    `tfsdk:"event_types"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	Subscriber     types.String `tfsdk:"external_subscriber"`
	Secret         types.String `tfsdk:"signing_secret_wo"`
	SecretClear    types.Bool   `tfsdk:"signing_secret_clear_wo"`
	SecretVersion  types.Int64  `tfsdk:"signing_secret_version"`
	Headers        types.Map    `tfsdk:"headers_wo"`
	HeadersClear   types.Bool   `tfsdk:"headers_clear_wo"`
	HeadersVersion types.Int64  `tfsdk:"headers_version"`
	Unverified     types.Bool   `tfsdk:"creation_unverified"`
}

type webhookResourceRemote struct {
	ID            string          `json:"id"`
	FormID        string          `json:"formId"`
	URL           string          `json:"url"`
	Events        []string        `json:"eventTypes"`
	Enabled       *bool           `json:"isEnabled"`
	Subscriber    *string         `json:"externalSubscriber"`
	Headers       json.RawMessage `json:"httpHeaders"`
	SigningSecret json.RawMessage `json:"signingSecret"`
	// subscriberMissing distinguishes an absent externalSubscriber key from null.
	subscriberMissing bool
}

func (w *webhookResourceRemote) UnmarshalJSON(data []byte) error {
	type remote webhookResourceRemote
	var value remote
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*w = webhookResourceRemote(value)
	_, present := fields["externalSubscriber"]
	w.subscriberMissing = !present
	return nil
}

var webhookResourceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var webhookResourceHeaderPattern = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

func NewWebhookResource() resource.Resource { return &webhookResource{} }
func (*webhookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}
func (*webhookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{Description: "Manage a form webhook. Import using form_id/webhook_id. Deleting the last webhook also removes the form's webhook integration.", Attributes: map[string]schema.Attribute{
		"id":                      schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"form_id":                 schema.StringAttribute{Required: true, PlanModifiers: replace, Description: "Form ID. Changing it replaces the webhook."},
		"url":                     schema.StringAttribute{Required: true, Description: "HTTPS endpoint without credentials. This value is stored in state; do not include secrets."},
		"event_types":             schema.SetAttribute{Required: true, ElementType: types.StringType, Description: "The event set must contain FORM_RESPONSE."},
		"enabled":                 schema.BoolAttribute{Required: true, Description: "New webhooks must be enabled. Existing webhooks can be disabled."},
		"external_subscriber":     schema.StringAttribute{Optional: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, Description: "External subscriber identifier. Changing it replaces the webhook."},
		"signing_secret_wo":       schema.StringAttribute{Optional: true, WriteOnly: true, Sensitive: true, Description: "Signing secret. This value is not stored in state; change its version to update it."},
		"signing_secret_clear_wo": schema.BoolAttribute{Optional: true, WriteOnly: true, Description: "Set to true with a changed signing secret version to clear the secret."},
		"signing_secret_version":  schema.Int64Attribute{Optional: true, Description: "Set an integer when supplying a secret. Change it to update or clear the secret; provide either a new secret or the clear flag."},
		"headers_wo":              schema.MapAttribute{Optional: true, WriteOnly: true, Sensitive: true, ElementType: types.StringType, Description: "Map of header names to values. Values are not stored in state; change the headers version to update them."},
		"headers_clear_wo":        schema.BoolAttribute{Optional: true, WriteOnly: true, Description: "Set to true with a changed headers version to clear all headers."},
		"headers_version":         schema.Int64Attribute{Optional: true, Description: "Set an integer when supplying headers. Change it to update or clear headers; provide either new values or the clear flag."},
		"creation_unverified":     unverifiedAttribute(),
	}}
}
func (r *webhookResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	var ok bool
	r.client, ok = req.ProviderData.(*tally.Client)
	if !ok {
		resp.Diagnostics.AddError("Invalid provider configuration", "The Tally client is unavailable.")
	}
}

// webhookSubscriberMissingKey is private state set while a read omits externalSubscriber.
const webhookSubscriberMissingKey = "external_subscriber_missing"

type webhookPrivateState interface {
	SetKey(context.Context, string, []byte) diag.Diagnostics
}

// webhookResourceRecordSubscriber keeps what the latest read showed for ModifyPlan,
// which a plan without a refresh runs without reading again.
func webhookResourceRecordSubscriber(ctx context.Context, private webhookPrivateState, item *webhookResourceRemote) diag.Diagnostics {
	var missing []byte
	if item.subscriberMissing {
		missing = []byte("true")
	}
	return private.SetKey(ctx, webhookSubscriberMissingKey, missing)
}

// Terraform core plans a replacement again with a null prior state before destroying the old object.
func (*webhookResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	if !req.State.Raw.IsNull() {
		missing, diagnostics := req.Private.GetKey(ctx, webhookSubscriberMissingKey)
		resp.Diagnostics.Append(diagnostics...)
		var prior, configured types.String
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("external_subscriber"), &prior)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("external_subscriber"), &configured)...)
		if !resp.Diagnostics.HasError() && missing != nil && prior.IsNull() && !configured.IsNull() {
			resp.Diagnostics.AddError("Unable to verify webhook", "Webhook external subscriber cannot be verified.")
		}
		return
	}
	var m webhookResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := webhookResourceCheckNew(ctx, m); err != nil {
		resp.Diagnostics.AddError("Invalid new webhook", err.Error())
	}
}

func webhookResourceCheckNew(ctx context.Context, m webhookResourceModel) error {
	known := func(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }
	if known(m.FormID) && !webhookResourceIDPattern.MatchString(m.FormID.ValueString()) {
		return fmt.Errorf("form_id is invalid.")
	}
	if known(m.URL) {
		if err := webhookResourceCheckURL(m.URL.ValueString()); err != nil {
			return err
		}
	}
	if known(m.Events) {
		elements := m.Events.Elements()
		if !slices.ContainsFunc(elements, attr.Value.IsUnknown) {
			if _, err := webhookResourceEvents(ctx, m.Events); err != nil {
				return err
			}
		} else if slices.ContainsFunc(elements, func(v attr.Value) bool {
			return !v.IsUnknown() && !v.Equal(types.StringValue("FORM_RESPONSE"))
		}) {
			return fmt.Errorf("event_types must contain FORM_RESPONSE.")
		}
	}
	if known(m.Enabled) && !m.Enabled.ValueBool() {
		return fmt.Errorf("A new webhook must be enabled.")
	}
	if (known(m.Secret) && m.SecretVersion.IsNull()) || (known(m.Headers) && m.HeadersVersion.IsNull()) {
		return fmt.Errorf("Secret values require a version.")
	}
	if known(m.Secret) && !webhookResourceSecretValid(m.Secret.ValueString()) {
		return fmt.Errorf("The signing secret is invalid.")
	}
	if (m.SecretClear.ValueBool() && known(m.Secret)) || (m.HeadersClear.ValueBool() && known(m.Headers)) {
		return fmt.Errorf("A value and its clear flag cannot be supplied together.")
	}
	if m.Secret.IsNull() && !m.SecretClear.IsUnknown() && !m.SecretClear.ValueBool() && known(m.SecretVersion) {
		return fmt.Errorf("A new signing secret version requires a value.")
	}
	if m.Headers.IsNull() && !m.HeadersClear.IsUnknown() && !m.HeadersClear.ValueBool() && known(m.HeadersVersion) {
		return fmt.Errorf("A new headers version requires values.")
	}
	if !known(m.Headers) {
		return nil
	}
	if len(m.Headers.Elements()) == 0 {
		return fmt.Errorf("Use the explicit clear flag to remove headers.")
	}
	seen := map[string]bool{}
	for name, element := range m.Headers.Elements() {
		value, ok := element.(types.String)
		if !ok || value.IsNull() {
			return fmt.Errorf("Header values must be known strings.")
		}
		// An unknown value reads as "", so only its name is checked here.
		if !webhookResourceHeaderValid(name, value.ValueString(), seen) {
			return fmt.Errorf("Invalid header name or value.")
		}
	}
	return nil
}

func webhookResourceInput(ctx context.Context, m webhookResourceModel, create bool) (map[string]any, error) {
	if m.FormID.IsNull() || m.FormID.IsUnknown() || !webhookResourceIDPattern.MatchString(m.FormID.ValueString()) || m.URL.IsNull() || m.URL.IsUnknown() || m.Events.IsNull() || m.Events.IsUnknown() || m.Enabled.IsNull() || m.Enabled.IsUnknown() {
		return nil, fmt.Errorf("Required attributes must be known and valid.")
	}
	if err := webhookResourceCheckURL(m.URL.ValueString()); err != nil {
		return nil, err
	}
	events, err := webhookResourceEvents(ctx, m.Events)
	if err != nil {
		return nil, err
	}
	if create && !m.Enabled.ValueBool() {
		return nil, fmt.Errorf("A new webhook must be enabled.")
	}
	if m.Subscriber.IsUnknown() || m.Secret.IsUnknown() || m.SecretClear.IsUnknown() || m.SecretVersion.IsUnknown() || m.Headers.IsUnknown() || m.HeadersClear.IsUnknown() || m.HeadersVersion.IsUnknown() {
		return nil, fmt.Errorf("Inputs must be known before sending.")
	}
	if (!m.Secret.IsNull() && m.SecretVersion.IsNull()) || (!m.Headers.IsNull() && m.HeadersVersion.IsNull()) {
		return nil, fmt.Errorf("Secret values require a version.")
	}
	if !m.Secret.IsNull() && !webhookResourceSecretValid(m.Secret.ValueString()) {
		return nil, fmt.Errorf("The signing secret is invalid.")
	}
	if (m.SecretClear.ValueBool() && !m.Secret.IsNull()) || (m.HeadersClear.ValueBool() && !m.Headers.IsNull()) {
		return nil, fmt.Errorf("A value and its clear flag cannot be supplied together.")
	}
	if !m.Headers.IsNull() {
		if _, err := webhookResourceHeaderValues(ctx, m.Headers); err != nil {
			return nil, err
		}
	}
	body := map[string]any{"url": m.URL.ValueString(), "eventTypes": events}
	if create {
		body["formId"] = m.FormID.ValueString()
		if !m.Subscriber.IsNull() {
			body["externalSubscriber"] = m.Subscriber.ValueString()
		}
	} else {
		body["isEnabled"] = m.Enabled.ValueBool()
	}
	return body, nil
}

func webhookResourceCheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || len(raw) > 2048 {
		return fmt.Errorf("URL must be HTTPS without credentials.")
	}
	return nil
}

func webhookResourceEvents(ctx context.Context, input types.Set) ([]string, error) {
	var events []string
	if d := input.ElementsAs(ctx, &events, false); d.HasError() || len(events) != 1 || events[0] != "FORM_RESPONSE" {
		return nil, fmt.Errorf("event_types must contain FORM_RESPONSE.")
	}
	return events, nil
}

func webhookResourceSecretValid(secret string) bool { return secret != "" && secret != "********" }

func webhookResourceHeaderValid(name, value string, seen map[string]bool) bool {
	if !webhookResourceHeaderPattern.MatchString(name) || seen[strings.ToLower(name)] || value == "********" {
		return false
	}
	for _, ch := range value {
		if (ch < 0x20 && ch != '\t') || ch == 0x7f {
			return false
		}
	}
	seen[strings.ToLower(name)] = true
	return true
}

func webhookResourceHeaderValues(ctx context.Context, input types.Map) (map[string]string, error) {
	var values map[string]string
	if d := input.ElementsAs(ctx, &values, false); d.HasError() {
		return nil, fmt.Errorf("Header values must be known strings.")
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("Use the explicit clear flag to remove headers.")
	}
	seen := map[string]bool{}
	for name, value := range values {
		if !webhookResourceHeaderValid(name, value, seen) {
			return nil, fmt.Errorf("Invalid header name or value.")
		}
	}
	return values, nil
}

func webhookResourceSecrets(ctx context.Context, body map[string]any, m webhookResourceModel, prior *webhookResourceModel, remote *webhookResourceRemote) error {
	secretChanged := prior == nil || !m.SecretVersion.Equal(prior.SecretVersion)
	if secretChanged {
		if prior != nil && m.SecretVersion.IsNull() {
			return fmt.Errorf("A signing secret change requires a version.")
		}
		if m.Secret.IsNull() {
			if prior != nil {
				if !m.SecretClear.ValueBool() {
					return fmt.Errorf("A changed signing secret version requires a value or explicit clear.")
				}
				body["signingSecret"] = nil
			} else if !m.SecretClear.ValueBool() && !m.SecretVersion.IsNull() {
				return fmt.Errorf("A new signing secret version requires a value.")
			}
		} else {
			body["signingSecret"] = m.Secret.ValueString()
		}
	} else {
		body["signingSecret"] = "********"
	}
	headersChanged := prior == nil || !m.HeadersVersion.Equal(prior.HeadersVersion)
	if headersChanged {
		if prior != nil && m.HeadersVersion.IsNull() {
			return fmt.Errorf("A header change requires a version.")
		}
		if m.Headers.IsNull() {
			if prior != nil {
				if !m.HeadersClear.ValueBool() {
					return fmt.Errorf("A changed headers version requires values or an explicit clear.")
				}
				body["httpHeaders"] = nil
			} else if !m.HeadersClear.ValueBool() && !m.HeadersVersion.IsNull() {
				return fmt.Errorf("A new headers version requires values.")
			}
			return nil
		}
		values, err := webhookResourceHeaderValues(ctx, m.Headers)
		if err != nil {
			return err
		}
		headers := make([]map[string]string, 0, len(values))
		for name, value := range values {
			headers = append(headers, map[string]string{"name": name, "value": value})
		}
		body["httpHeaders"] = headers
	} else {
		if remote.Headers == nil {
			return fmt.Errorf("Existing headers cannot be verified.")
		}
		if string(remote.Headers) == "null" {
			body["httpHeaders"] = nil
			return nil
		}
		var saved []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(remote.Headers, &saved) != nil || saved == nil {
			return fmt.Errorf("Existing headers cannot be verified.")
		}
		headers := make([]map[string]string, 0, len(saved))
		seen := map[string]bool{}
		for _, h := range saved {
			if !webhookResourceHeaderPattern.MatchString(h.Name) || seen[strings.ToLower(h.Name)] {
				return fmt.Errorf("Existing header names cannot be verified.")
			}
			seen[strings.ToLower(h.Name)] = true
			headers = append(headers, map[string]string{"name": h.Name, "value": "********"})
		}
		body["httpHeaders"] = headers
	}
	return nil
}

func (r *webhookResource) lookup(ctx context.Context, m webhookResourceModel) (*webhookResourceRemote, error) {
	if m.ID.IsNull() || m.ID.IsUnknown() || !webhookResourceIDPattern.MatchString(m.ID.ValueString()) || m.FormID.IsNull() || !webhookResourceIDPattern.MatchString(m.FormID.ValueString()) {
		return nil, fmt.Errorf("Invalid webhook identity.")
	}
	items, err := r.client.List(ctx, tally.Request{Operation: tally.ListWebhooks, ExpectedStatus: 200, Query: url.Values{"formId": {m.FormID.ValueString()}}})
	if err != nil {
		return nil, err
	}
	var matched *webhookResourceRemote
	for _, raw := range items {
		var item webhookResourceRemote
		if json.Unmarshal(raw, &item) != nil {
			return nil, fmt.Errorf("Invalid webhook response.")
		}
		if !webhookResourceIDPattern.MatchString(item.ID) || item.FormID != m.FormID.ValueString() {
			return nil, fmt.Errorf("Webhook identity or parent cannot be verified.")
		}
		if item.ID == m.ID.ValueString() {
			if item.URL == "" || item.Enabled == nil || len(item.Events) != 1 || item.Events[0] != "FORM_RESPONSE" {
				return nil, fmt.Errorf("Webhook identity or attributes cannot be verified.")
			}
			// Reading a missing key as null would plan a replacement.
			if item.subscriberMissing && !m.Subscriber.IsNull() {
				return nil, fmt.Errorf("Webhook external subscriber cannot be verified.")
			}
			matched = &item
		}
	}
	if matched != nil {
		return matched, nil
	}
	return nil, fmt.Errorf("Webhook was not found in the accessible form; retain state and verify access.")
}

func webhookResourceApplyRemote(ctx context.Context, m *webhookResourceModel, item *webhookResourceRemote) error {
	m.URL = types.StringValue(item.URL)
	m.Enabled = types.BoolValue(*item.Enabled)
	if item.Subscriber == nil {
		m.Subscriber = types.StringNull()
	} else {
		m.Subscriber = types.StringValue(*item.Subscriber)
	}
	values := make([]attr.Value, 0, len(item.Events))
	for _, v := range item.Events {
		values = append(values, types.StringValue(v))
	}
	set, d := types.SetValue(types.StringType, values)
	if d.HasError() {
		return fmt.Errorf("Invalid events.")
	}
	m.Events = set
	return nil
}

func webhookResourceMatches(m webhookResourceModel, item *webhookResourceRemote) bool {
	if item.URL != m.URL.ValueString() || item.Enabled == nil || *item.Enabled != m.Enabled.ValueBool() || len(item.Events) != 1 || item.Events[0] != "FORM_RESPONSE" {
		return false
	}
	if item.Subscriber == nil {
		return m.Subscriber.IsNull()
	}
	return !m.Subscriber.IsNull() && !m.Subscriber.IsUnknown() && *item.Subscriber == m.Subscriber.ValueString()
}

func webhookResourceSecretsMatch(body map[string]any, prior, observed *webhookResourceRemote) bool {
	if requested, ok := body["signingSecret"]; ok {
		expected := `"********"`
		if requested == nil {
			expected = "null"
		} else if requested == "********" && prior != nil {
			expected = string(prior.SigningSecret)
		}
		if (expected != "null" && expected != `"********"`) || string(observed.SigningSecret) != expected {
			return false
		}
	}
	if requested, ok := body["httpHeaders"]; ok {
		var expected []struct {
			Name string `json:"name"`
		}
		encoded, err := json.Marshal(requested)
		if err != nil || json.Unmarshal(encoded, &expected) != nil {
			return false
		}
		if len(observed.Headers) == 0 {
			return false
		}
		var actual []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(observed.Headers, &actual) != nil || len(actual) != len(expected) {
			return false
		}
		seen := make(map[string]bool, len(expected))
		for _, h := range expected {
			seen[strings.ToLower(h.Name)] = true
		}
		for _, h := range actual {
			key := strings.ToLower(h.Name)
			if !seen[key] {
				return false
			}
			delete(seen, key)
		}
		if len(seen) != 0 {
			return false
		}
	}
	return true
}

func (r *webhookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m webhookResourceModel
	var subscriber types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("external_subscriber"), &subscriber)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("signing_secret_wo"), &m.Secret)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("signing_secret_clear_wo"), &m.SecretClear)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("headers_wo"), &m.Headers)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("headers_clear_wo"), &m.HeadersClear)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if subscriber.IsUnknown() {
		resp.Diagnostics.AddError("Invalid webhook", "The external subscriber must be known before sending.")
		return
	}
	body, err := webhookResourceInput(ctx, m, true)
	if err == nil {
		err = webhookResourceSecrets(ctx, body, m, nil, nil)
	}
	if err != nil {
		resp.Diagnostics.AddError("Invalid webhook", err.Error())
		return
	}
	var result webhookResourceRemote
	err = r.client.Do(ctx, tally.Request{Operation: tally.CreateWebhook, ExpectedStatus: 201, Body: body}, &result)
	if err != nil || !webhookResourceIDPattern.MatchString(result.ID) {
		resp.Diagnostics.AddError("Webhook creation outcome unknown", "List webhooks with the tally_webhooks data source and import an existing one as form_id/webhook_id before applying again.")
		return
	}
	m.ID = types.StringValue(result.ID)
	secretVersion, headersVersion := m.SecretVersion, m.HeadersVersion
	m.SecretVersion = types.Int64Null()
	m.HeadersVersion = types.Int64Null()
	m.Secret = types.StringNull()
	m.SecretClear = types.BoolNull()
	m.Headers = types.MapNull(types.StringType)
	m.HeadersClear = types.BoolNull()
	m.Unverified = types.BoolValue(true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	item, err := r.lookup(ctx, m)
	if err == nil {
		resp.Diagnostics.Append(webhookResourceRecordSubscriber(ctx, resp.Private, item)...)
	}
	if err != nil || !webhookResourceMatches(m, item) || !webhookResourceSecretsMatch(body, nil, item) {
		resp.Diagnostics.AddError("Unable to verify webhook creation", "The webhook ID is retained. "+unverifiedRecovery)
		return
	}
	m.Unverified = types.BoolNull()
	m.SecretVersion, m.HeadersVersion = secretVersion, headersVersion
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *webhookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified webhook is not read") {
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m webhookResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item, err := r.lookup(ctx, m)
	if err == nil {
		err = webhookResourceApplyRemote(ctx, &m, item)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to verify webhook", err.Error())
		return
	}
	resp.Diagnostics.Append(webhookResourceRecordSubscriber(ctx, resp.Private, item)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *webhookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified webhook is not updated") {
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m, prior webhookResourceModel
	var subscriber types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("external_subscriber"), &subscriber)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("signing_secret_wo"), &m.Secret)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("signing_secret_clear_wo"), &m.SecretClear)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("headers_wo"), &m.Headers)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("headers_clear_wo"), &m.HeadersClear)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if subscriber.IsUnknown() {
		resp.Diagnostics.AddError("Invalid webhook", "The external subscriber must be known before sending.")
		return
	}
	body, err := webhookResourceInput(ctx, m, false)
	if err == nil && (!m.FormID.Equal(prior.FormID) || !m.Subscriber.Equal(prior.Subscriber)) {
		err = fmt.Errorf("Form and external subscriber changes require replacement.")
	}
	var item *webhookResourceRemote
	if err == nil {
		item, err = r.lookup(ctx, prior)
	}
	before := item
	if err == nil {
		err = webhookResourceSecrets(ctx, body, m, &prior, item)
	}
	if err == nil {
		err = r.client.Do(ctx, tally.Request{Operation: tally.UpdateWebhook, ExpectedStatus: 204, IDs: map[string]string{"webhookId": prior.ID.ValueString()}, Body: body}, nil)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to update webhook", err.Error())
		return
	}
	item, err = r.lookup(ctx, prior)
	if err == nil {
		resp.Diagnostics.Append(webhookResourceRecordSubscriber(ctx, resp.Private, item)...)
	}
	if err != nil || !webhookResourceMatches(m, item) || !webhookResourceSecretsMatch(body, before, item) {
		resp.Diagnostics.AddError("Unable to verify webhook update", "The service response does not confirm the planned configuration. Check the webhook before applying again.")
		return
	}
	m.Secret = types.StringNull()
	m.SecretClear = types.BoolNull()
	m.Headers = types.MapNull(types.StringType)
	m.HeadersClear = types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *webhookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified webhook is not deleted") {
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m webhookResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.lookup(ctx, m)
	if err == nil {
		err = r.client.Do(ctx, tally.Request{Operation: tally.DeleteWebhook, ExpectedStatus: 204, IDs: map[string]string{"webhookId": m.ID.ValueString()}}, nil)
	}
	if err == nil {
		var form struct {
			ID string `json:"id"`
		}
		err = r.client.Do(ctx, tally.Request{Operation: tally.GetForm, ExpectedStatus: 200, IDs: map[string]string{"formId": m.FormID.ValueString()}}, &form)
		if err == nil && form.ID != m.FormID.ValueString() {
			err = fmt.Errorf("The parent form cannot be verified.")
		}
	}
	if err == nil {
		for _, query := range []url.Values{{"formId": {m.FormID.ValueString()}}, nil} {
			var items []json.RawMessage
			items, err = r.client.List(ctx, tally.Request{Operation: tally.ListWebhooks, ExpectedStatus: 200, Query: query})
			if err != nil {
				break
			}
			for _, raw := range items {
				var item struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(raw, &item) != nil || !webhookResourceIDPattern.MatchString(item.ID) || item.ID == m.ID.ValueString() {
					err = fmt.Errorf("Webhook deletion cannot be confirmed.")
					break
				}
			}
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete webhook", "Check the webhook and its parent before retrying. If deletion succeeded, remove its configuration and use terraform state rm before the next apply. "+err.Error())
	}
}
func (*webhookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || !webhookResourceIDPattern.MatchString(parts[0]) || !webhookResourceIDPattern.MatchString(parts[1]) {
		resp.Diagnostics.AddError("Invalid import ID", "Expected form_id/webhook_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("form_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
