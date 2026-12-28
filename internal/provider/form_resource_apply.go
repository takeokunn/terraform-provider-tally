package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

func formResourcePatchBody(m, old formResourceModel, current formResourceAPI, settings map[string]json.RawMessage, writeSettings, passwordChange bool, password any, blocksChanged, statusChanged bool, title *string) (tally.Operation, map[string]any, error) {
	var blocks []any
	if err := formResourceDecode(m.Blocks.ValueString(), &blocks); err != nil {
		return "", nil, err
	}
	nameChanged := title != nil && *title != old.Name.ValueString()
	op := tally.UpdateBlocks
	body := map[string]any{"blocks": blocks}
	if statusChanged || writeSettings || nameChanged {
		op = tally.UpdateForm
		body = map[string]any{}
		if blocksChanged {
			body["blocks"] = blocks
		}
		if statusChanged {
			body["status"] = m.Status.ValueString()
		}
		if nameChanged {
			body["name"] = *title
		}
		if writeSettings {
			remote, err := formResourceRemoteSettings(current.Settings)
			if err != nil {
				return "", nil, err
			}
			merged, err := formResourcePatchSettings(remote, settings, passwordChange, password)
			if err != nil {
				return "", nil, err
			}
			body["settings"] = merged
		}
	}
	if !tally.ValidateRequestBody(op, body) {
		return "", nil, fmt.Errorf("the update does not satisfy the Tally API schema")
	}
	return op, body, nil
}

func (r *formResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified form is not updated") {
		return
	}
	var old, plan, config formResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &plan.Password)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_clear_wo"), &plan.PasswordClear)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !formResourceValidID(old.ID) || config.Blocks.IsUnknown() || plan.WorkspaceID.IsUnknown() || plan.Status.IsUnknown() || plan.Settings.IsUnknown() || plan.Questions.IsUnknown() {
		resp.Diagnostics.AddError("Invalid form update", "The form ID and configured update values must be known.")
		return
	}
	if !plan.WorkspaceID.Equal(old.WorkspaceID) || !plan.FolderID.Equal(old.FolderID) || !plan.TemplateID.Equal(old.TemplateID) {
		resp.Diagnostics.AddError("Creation-only attribute changed", "Restore the previous workspace, folder, and template values.")
		return
	}
	passwordChange, password, err := formResourcePasswordAction(plan, &old)
	if err != nil {
		resp.Diagnostics.AddError("Invalid password arguments", err.Error())
		return
	}
	priorQuestions, err := formResourceQuestionTitles(old.Questions)
	if err != nil {
		resp.Diagnostics.AddError("Invalid question titles", err.Error())
		return
	}
	targetQuestions, err := formResourceQuestionTitles(plan.Questions)
	if err != nil {
		resp.Diagnostics.AddError("Invalid question titles", err.Error())
		return
	}
	priorSettings, err := formResourceSettingsMap(old.Settings)
	if err != nil {
		resp.Diagnostics.AddError("Invalid settings", err.Error())
		return
	}
	targetSettings, err := formResourceSettingsMap(plan.Settings)
	if err != nil {
		resp.Diagnostics.AddError("Invalid settings", err.Error())
		return
	}
	blocksConfigured := !config.Blocks.IsNull()
	if !blocksConfigured {
		plan.Blocks = old.Blocks
	}
	if plan.Blocks.IsNull() || plan.Blocks.IsUnknown() {
		resp.Diagnostics.AddError("Invalid form update", "blocks_json must be known before apply.")
		return
	}
	_, title, err := formResourceBody(plan)
	if err != nil {
		resp.Diagnostics.AddError("Invalid form", err.Error())
		return
	}
	if !blocksConfigured {
		title = nil
	}
	blocksChanged := blocksConfigured && formResourceChanged(old.Blocks, plan.Blocks)
	statusChanged := !old.Status.Equal(plan.Status)
	questionChanges := formResourceChangedQuestionIDs(priorQuestions, targetQuestions)
	if blocksChanged && len(questionChanges) > 0 {
		resp.Diagnostics.AddError("Separate block and question changes", "Temporarily remove added or changed IDs from question_titles, apply the blocks, and restore the IDs in the next apply.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	current, err := r.fetch(ctx, old.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Verify form failed", err.Error())
		return
	}
	if !formResourceSnapshotMatches(current, old) {
		resp.Diagnostics.AddError("Form changed since refresh", "Refresh and review the form before applying the update.")
		return
	}
	var beforeSettings map[string]json.RawMessage
	if len(current.Settings) > 0 && string(current.Settings) != "null" {
		beforeSettings, err = formResourceRemoteSettings(current.Settings)
		if err != nil {
			resp.Diagnostics.AddError("Read settings failed", err.Error())
			return
		}
	}
	if len(targetSettings) > 0 && beforeSettings == nil {
		resp.Diagnostics.AddError("Read settings failed", "The API did not return settings.")
		return
	}
	if !formResourceManagedSettingsMatch(priorSettings, targetSettings, beforeSettings) {
		resp.Diagnostics.AddError("Settings changed since refresh", "Refresh and review settings before applying.")
		return
	}
	var remoteQuestions map[string]formResourceQuestion
	if len(targetQuestions) > 0 {
		remoteQuestions, err = r.questions(ctx, old.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Read questions failed", err.Error())
			return
		}
		for id := range targetQuestions {
			q, ok := remoteQuestions[id]
			if !ok || q.IsDeleted || q.Title == nil {
				resp.Diagnostics.AddError("Question unavailable", "A managed question is missing, deleted, or has no title.")
				return
			}
			if previous, ok := priorQuestions[id]; ok && *q.Title != previous {
				resp.Diagnostics.AddError("Question changed since refresh", "Refresh and review question titles before applying.")
				return
			}
		}
	}
	settingsChanged := formResourceSettingsChanged(targetSettings, beforeSettings)
	writeSettings := settingsChanged || passwordChange
	nameChanged := title != nil && *title != old.Name.ValueString()
	writeForm := blocksChanged || statusChanged || writeSettings || nameChanged
	var op tally.Operation
	var body map[string]any
	if writeForm {
		op, body, err = formResourcePatchBody(plan, old, current, targetSettings, writeSettings, passwordChange, password, blocksChanged, statusChanged, title)
		if err != nil {
			resp.Diagnostics.AddError("Unsafe form update", err.Error())
			return
		}
	}
	var titleWrites []string
	for id, target := range targetQuestions {
		if q := remoteQuestions[id]; q.Title != nil && *q.Title != target {
			titleWrites = append(titleWrites, id)
		}
	}
	sort.Strings(titleWrites)
	for _, id := range titleWrites {
		var response formResourceQuestion
		err := r.client.Do(ctx, tally.Request{Operation: tally.UpdateQuestion, IDs: map[string]string{"formId": old.ID.ValueString(), "questionId": id}, Body: map[string]any{"title": targetQuestions[id]}}, &response)
		if err != nil || response.ID != id || (response.FormID != nil && *response.FormID != old.ID.ValueString()) {
			resp.Diagnostics.AddError("Update question failed", "Inspect the form and refresh before retrying.")
			return
		}
	}
	if len(titleWrites) > 0 && writeForm {
		current, err = r.fetch(ctx, old.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Read form failed", err.Error())
			return
		}
		if blocksConfigured && !formResourceJSONEqual(string(current.Blocks), plan.Blocks.ValueString()) {
			questions, qerr := r.questions(ctx, old.ID.ValueString())
			if qerr != nil {
				resp.Diagnostics.AddError("Read questions failed", qerr.Error())
				return
			}
			observed, _, oerr := formResourceObserved(ctx, plan, current, questions, targetQuestions)
			if oerr == nil {
				observed.PasswordVersion = old.PasswordVersion
				resp.Diagnostics.Append(resp.State.Set(ctx, &observed)...)
			}
			resp.Diagnostics.AddError("Blocks changed after question update", "Align blocks_json with the observed state before applying again.")
			return
		}
		var refreshedSettings map[string]json.RawMessage
		if len(current.Settings) > 0 && string(current.Settings) != "null" {
			refreshedSettings, err = formResourceRemoteSettings(current.Settings)
			if err != nil {
				resp.Diagnostics.AddError("Read settings failed", err.Error())
				return
			}
		}
		bad, warnings := formResourceUnmanagedChanges(beforeSettings, refreshedSettings, targetSettings, false)
		if len(bad) > 0 {
			resp.Diagnostics.AddError("Unmanaged settings changed", "The following settings changed: "+strings.Join(bad, ", ")+". Refresh and review the form before applying again.")
			return
		}
		if len(warnings) > 0 {
			resp.Diagnostics.AddWarning("Unmanaged settings changed", "The following settings changed: "+strings.Join(warnings, ", "))
		}
		beforeSettings = refreshedSettings
		if writeSettings {
			op, body, err = formResourcePatchBody(plan, old, current, targetSettings, writeSettings, passwordChange, password, blocksChanged, statusChanged, title)
			if err != nil {
				resp.Diagnostics.AddError("Unsafe form update", err.Error())
				return
			}
		}
	}
	if writeForm {
		var response struct {
			ID   string `json:"id"`
			UUID string `json:"uuid"`
		}
		if err := r.client.Do(ctx, tally.Request{Operation: op, IDs: map[string]string{"formId": old.ID.ValueString()}, Body: body}, &response); err != nil {
			resp.Diagnostics.AddError("Update form failed", "Inspect the form and refresh before retrying.")
			return
		}
		if op == tally.UpdateForm && response.ID != old.ID.ValueString() {
			resp.Diagnostics.AddError("Update form failed", "The response has a different form ID. Refresh before retrying.")
			return
		}
		if op == tally.UpdateBlocks {
			var requested []struct {
				UUID string `json:"uuid"`
			}
			_ = json.Unmarshal([]byte(plan.Blocks.ValueString()), &requested)
			found := false
			for _, b := range requested {
				if b.UUID == response.UUID {
					found = true
					break
				}
			}
			if !found {
				resp.Diagnostics.AddError("Update form failed", "The response has an unexpected block ID. Refresh before retrying.")
				return
			}
		}
	}
	observed := current
	afterQuestions := remoteQuestions
	if len(titleWrites) > 0 || writeForm {
		observed, err = r.fetch(ctx, old.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Read form failed", "Refresh the form before retrying.")
			return
		}
		if len(targetQuestions) > 0 {
			afterQuestions, err = r.questions(ctx, old.ID.ValueString())
			if err != nil {
				resp.Diagnostics.AddError("Read questions failed", "Refresh the form before retrying.")
				return
			}
		}
	}
	var afterSettings map[string]json.RawMessage
	if len(observed.Settings) > 0 && string(observed.Settings) != "null" {
		afterSettings, err = formResourceRemoteSettings(observed.Settings)
		if err != nil {
			resp.Diagnostics.AddError("Read settings failed", err.Error())
			return
		}
	}
	managed := make(map[string]json.RawMessage, len(targetSettings)+1)
	for key, value := range targetSettings {
		managed[key] = value
	}
	if passwordChange {
		managed["password"] = nil
	}
	badUnmanaged, warnings := formResourceUnmanagedChanges(beforeSettings, afterSettings, managed, writeSettings)
	if len(warnings) > 0 {
		resp.Diagnostics.AddWarning("Unmanaged settings changed", "The following settings changed: "+strings.Join(warnings, ", "))
	}
	projected, missing, err := formResourceObserved(ctx, plan, observed, afterQuestions, targetQuestions)
	if err != nil {
		if len(badUnmanaged) > 0 {
			resp.Diagnostics.AddError("Unmanaged settings changed", "The following settings changed: "+strings.Join(badUnmanaged, ", ")+".")
		}
		resp.Diagnostics.AddError("Verify update failed", "A managed value is missing from the observed form. Refresh before retrying.")
		return
	}
	if len(missing) > 0 {
		resp.Diagnostics.AddWarning("Questions no longer available", "The following question IDs were removed from state: "+strings.Join(missing, ", "))
	}
	mismatch := len(badUnmanaged) > 0 || observed.Status != plan.Status.ValueString() || (blocksConfigured && !formResourceJSONEqual(string(observed.Blocks), plan.Blocks.ValueString())) || (title != nil && *observed.Name != *title) || !formResourceSettingsMatch(plan.Settings, observed.Settings) || len(missing) > 0
	for id, wanted := range targetQuestions {
		q, ok := afterQuestions[id]
		if !ok || q.IsDeleted || q.Title == nil || *q.Title != wanted {
			mismatch = true
		}
	}
	if passwordChange {
		value, ok := afterSettings["password"]
		if afterSettings == nil {
			mismatch = true
			resp.Diagnostics.AddError("Unable to verify password", "The response has no settings object, so the password change cannot be verified. Check the form in Tally before retrying.")
		}
		if password == nil && (!ok || strings.TrimSpace(string(value)) != "null") {
			mismatch = true
		}
		if password != nil && (!ok || strings.TrimSpace(string(value)) == "null") {
			mismatch = true
		}
	}
	if observed.HasDraftBlocks != nil && *observed.HasDraftBlocks && plan.Status.ValueString() == "PUBLISHED" {
		resp.Diagnostics.AddWarning("Unpublished draft blocks", "The published form has unpublished draft blocks.")
	}
	if mismatch {
		projected.PasswordVersion = old.PasswordVersion
		resp.Diagnostics.Append(resp.State.Set(ctx, &projected)...)
		if len(badUnmanaged) > 0 {
			resp.Diagnostics.AddError("Unmanaged settings changed", "The following settings changed: "+strings.Join(badUnmanaged, ", ")+".")
		}
		resp.Diagnostics.AddError("Form does not match the plan", "Review the observed state and align the configuration before applying again.")
		return
	}
	if !blocksConfigured {
		plan.Blocks = projected.Blocks
	}
	plan.Name = projected.Name
	plan.ID = old.ID
	plan.Password = types.StringNull()
	plan.PasswordClear = types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}
