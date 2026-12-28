package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type formResourceQuestion struct {
	ID        string  `json:"id"`
	FormID    *string `json:"formId"`
	Title     *string `json:"title"`
	IsDeleted bool    `json:"isDeleted"`
}

func formResourceQuestionTitles(value types.Map) (map[string]string, error) {
	result := map[string]string{}
	if value.IsNull() {
		return result, nil
	}
	if value.IsUnknown() {
		return nil, errors.New("question_titles must be known")
	}
	for id, raw := range value.Elements() {
		v, ok := raw.(types.String)
		if !formResourceIdentifier.MatchString(id) || !ok || v.IsNull() || v.IsUnknown() {
			return nil, errors.New("question IDs and titles must be valid and known")
		}
		result[id] = v.ValueString()
	}
	return result, nil
}

func (r *formResource) questions(ctx context.Context, id string) (map[string]formResourceQuestion, error) {
	var result struct {
		Questions json.RawMessage `json:"questions"`
	}
	if err := r.client.Do(ctx, tally.Request{Operation: tally.ListQuestions, IDs: map[string]string{"formId": id}}, &result); err != nil {
		return nil, err
	}
	var list []formResourceQuestion
	if json.Unmarshal(result.Questions, &list) != nil || list == nil {
		return nil, errors.New("question response is incomplete")
	}
	questions := make(map[string]formResourceQuestion, len(list))
	for _, item := range list {
		if !formResourceIdentifier.MatchString(item.ID) || (item.FormID != nil && *item.FormID != id) {
			return nil, errors.New("question response has an invalid identity")
		}
		if _, exists := questions[item.ID]; exists {
			return nil, errors.New("question response contains duplicate IDs")
		}
		questions[item.ID] = item
	}
	return questions, nil
}

func formResourceSettingsMap(value formResourceJSONValue) (map[string]json.RawMessage, error) {
	if value.IsNull() {
		return map[string]json.RawMessage{}, nil
	}
	if value.IsUnknown() {
		return nil, errors.New("settings_json must be known")
	}
	if _, err := formResourceSettings(value.ValueString()); err != nil {
		return nil, err
	}
	var settings map[string]json.RawMessage
	if json.Unmarshal([]byte(value.ValueString()), &settings) != nil || settings == nil {
		return nil, errors.New("settings_json must be an object")
	}
	return settings, nil
}

func formResourceRemoteSettings(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var settings map[string]json.RawMessage
	if json.Unmarshal(raw, &settings) != nil || settings == nil {
		return nil, errors.New("the form response has no settings object")
	}
	return settings, nil
}

func formResourceRawEqual(a, b json.RawMessage) bool {
	return formResourceJSONEqual(string(a), string(b))
}

func formResourceProjectSettings(target formResourceJSONValue, remote map[string]json.RawMessage) (formResourceJSONValue, error) {
	if target.IsNull() {
		return target, nil
	}
	managed, err := formResourceSettingsMap(target)
	if err != nil {
		return target, err
	}
	projected := map[string]json.RawMessage{}
	for key := range managed {
		value, ok := remote[key]
		if !ok {
			return target, errors.New("a managed setting is missing")
		}
		projected[key] = value
	}
	encoded, err := json.Marshal(projected)
	if err != nil {
		return target, err
	}
	if _, err := formResourceSettings(string(encoded)); err != nil {
		return target, err
	}
	return formResourceJSON(string(encoded)), nil
}

func formResourceChangedQuestionIDs(old, target map[string]string) []string {
	var ids []string
	for id, value := range target {
		if prior, ok := old[id]; !ok || prior != value {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func formResourcePasswordAction(m formResourceModel, old *formResourceModel) (bool, any, error) {
	if m.Password.IsUnknown() || m.PasswordClear.IsUnknown() || m.PasswordVersion.IsUnknown() {
		return false, nil, errors.New("password arguments must be known")
	}
	hasValue := !m.Password.IsNull()
	clear := !m.PasswordClear.IsNull() && m.PasswordClear.ValueBool()
	if hasValue && (strings.TrimSpace(m.Password.ValueString()) == "" || strings.Contains(m.Password.ValueString(), "********")) {
		return false, nil, errors.New("password must be non-empty and must not be a mask")
	}
	if hasValue && clear {
		return false, nil, errors.New("password and clear cannot be supplied together")
	}
	if (hasValue || clear) && m.PasswordVersion.IsNull() {
		return false, nil, errors.New("password_version is required")
	}
	if old == nil {
		if clear || (!m.PasswordVersion.IsNull() && !hasValue) {
			return false, nil, errors.New("creating a password version requires a password")
		}
		if hasValue {
			return true, m.Password.ValueString(), nil
		}
		return false, nil, nil
	}
	if !old.PasswordVersion.IsNull() && m.PasswordVersion.IsNull() {
		return false, nil, errors.New("password_version cannot be removed")
	}
	if !m.PasswordVersion.Equal(old.PasswordVersion) {
		if !hasValue && !clear {
			return false, nil, errors.New("a changed password version requires a value or explicit clear")
		}
		if clear {
			return true, nil, nil
		}
		return true, m.Password.ValueString(), nil
	}
	return false, nil, nil
}

func formResourcePatchSettings(remote map[string]json.RawMessage, target map[string]json.RawMessage, m formResourceModel, passwordChange bool, password any) (map[string]any, error) {
	result := make(map[string]any, len(remote)+len(target)+1)
	for key, value := range remote {
		if key != "password" {
			result[key] = value
		}
	}
	observed, err := json.Marshal(result)
	if err != nil {
		return nil, errors.New("the observed settings cannot be encoded")
	}
	if _, err := formResourceSettings(string(observed)); err != nil {
		return nil, errors.New("the observed settings contain a password field")
	}
	for key, value := range target {
		result[key] = value
	}
	if passwordChange {
		result["password"] = password
		return result, nil
	}
	if !m.Password.IsNull() && !m.Password.IsUnknown() && (m.PasswordClear.IsNull() || !m.PasswordClear.ValueBool()) {
		result["password"] = m.Password.ValueString()
		return result, nil
	}
	value, present := remote["password"]
	if !present || strings.TrimSpace(string(value)) != "null" {
		return nil, errors.New("a password value is required to preserve the existing password")
	}
	result["password"] = nil
	return result, nil
}

func formResourceUnmanagedChanges(before, after map[string]json.RawMessage, managed map[string]json.RawMessage, wroteSettings bool) (bool, []string) {
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	var warnings []string
	for key := range keys {
		if _, ok := managed[key]; ok {
			continue
		}
		a, hasA := before[key]
		b, hasB := after[key]
		if hasA == hasB && (!hasA || formResourceRawEqual(a, b)) {
			continue
		}
		if wroteSettings || (key == "password" && !hasA && hasB) || (hasA && !hasB) || (hasA && hasB && strings.TrimSpace(string(b)) == "null" && strings.TrimSpace(string(a)) != "null") {
			return true, nil
		}
		warnings = append(warnings, key)
	}
	sort.Strings(warnings)
	return false, warnings
}

func formResourceQuestionProjection(target map[string]string, remote map[string]formResourceQuestion) (map[string]string, []string, error) {
	result := map[string]string{}
	var missing []string
	for id := range target {
		question, ok := remote[id]
		if !ok || question.IsDeleted {
			missing = append(missing, id)
			continue
		}
		if question.Title == nil {
			return nil, nil, fmt.Errorf("managed question %s has no title", id)
		}
		result[id] = *question.Title
	}
	sort.Strings(missing)
	return result, missing, nil
}

func formResourceObserved(ctx context.Context, model formResourceModel, form formResourceAPI, questions map[string]formResourceQuestion, target map[string]string) (formResourceModel, []string, error) {
	model.ID = types.StringValue(form.ID)
	model.WorkspaceID = types.StringValue(form.WorkspaceID)
	model.Name = types.StringValue(*form.Name)
	model.Status = types.StringValue(form.Status)
	model.Blocks = formResourceJSON(string(form.Blocks))
	model.Password = types.StringNull()
	model.PasswordClear = types.BoolNull()
	if !model.Settings.IsNull() {
		managed, err := formResourceSettingsMap(model.Settings)
		if err != nil {
			return model, nil, err
		}
		if len(managed) > 0 {
			settings, err := formResourceRemoteSettings(form.Settings)
			if err != nil {
				return model, nil, err
			}
			model.Settings, err = formResourceProjectSettings(model.Settings, settings)
			if err != nil {
				return model, nil, err
			}
		}
	}
	if !model.Questions.IsNull() {
		projected, missing, err := formResourceQuestionProjection(target, questions)
		if err != nil {
			return model, nil, err
		}
		value, diagnostics := types.MapValueFrom(ctx, types.StringType, projected)
		if diagnostics.HasError() {
			return model, nil, errors.New("question state cannot be encoded")
		}
		model.Questions = value
		return model, missing, nil
	}
	return model, nil, nil
}

func formResourceManagedSettingsMatch(prior, target, observed map[string]json.RawMessage) bool {
	for key, value := range prior {
		if _, managed := target[key]; !managed {
			continue
		}
		remote, ok := observed[key]
		if !ok || !formResourceRawEqual(value, remote) {
			return false
		}
	}
	return true
}

func formResourceSettingsChanged(target, observed map[string]json.RawMessage) bool {
	for key, value := range target {
		current, ok := observed[key]
		if !ok || !formResourceRawEqual(value, current) {
			return true
		}
	}
	return false
}
