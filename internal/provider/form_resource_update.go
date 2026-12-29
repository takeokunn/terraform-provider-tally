package provider

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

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

func formResourcePatchSettings(remote map[string]json.RawMessage, target map[string]json.RawMessage, passwordChange bool, password any) (map[string]any, error) {
	result := make(map[string]any, len(target)+1)
	for key, value := range target {
		result[key] = value
	}
	if passwordChange {
		result["password"] = password
		return result, nil
	}
	value, present := remote["password"]
	if !present || strings.TrimSpace(string(value)) != "null" {
		return nil, errors.New("change password_version and supply password_wo or password_clear_wo to update settings safely")
	}
	return result, nil
}

func formResourceUnmanagedChanges(before, after map[string]json.RawMessage, managed map[string]json.RawMessage, wroteSettings bool) ([]string, []string) {
	keys := map[string]bool{}
	for key := range before {
		keys[key] = true
	}
	for key := range after {
		keys[key] = true
	}
	var errors, warnings []string
	for key := range keys {
		if _, ok := managed[key]; ok {
			continue
		}
		a, hasA := before[key]
		b, hasB := after[key]
		if hasA == hasB && (!hasA || formResourceRawEqual(a, b)) {
			continue
		}
		if wroteSettings || key == "password" || (hasA && !hasB) || (hasA && hasB && strings.TrimSpace(string(b)) == "null" && strings.TrimSpace(string(a)) != "null") {
			errors = append(errors, key)
			continue
		}
		warnings = append(warnings, key)
	}
	sort.Strings(warnings)
	sort.Strings(errors)
	return errors, warnings
}

func formResourceObserved(model formResourceModel, form formResourceAPI) (formResourceModel, error) {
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
			return model, err
		}
		if len(managed) > 0 {
			settings, err := formResourceRemoteSettings(form.Settings)
			if err != nil {
				return model, err
			}
			model.Settings, err = formResourceProjectSettings(model.Settings, settings)
			if err != nil {
				return model, err
			}
		}
	}
	return model, nil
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
