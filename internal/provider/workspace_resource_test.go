package provider_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

type workspaceFolderTransport struct {
	folder         bool
	exists         bool
	name           string
	parent         *string
	withParent     bool
	withChild      bool
	withForm       bool
	badPage        bool
	patchBody      map[string]any
	location       string
	denyAfterWrite bool
	next           int
	denied         bool
	requests       []string
}

func (m *workspaceFolderTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	m.requests = append(m.requests, r.Method+" "+r.URL.Path)
	status := 200
	var out any
	path := r.URL.Path
	if m.denied {
		status = 403
	} else if path == "/forms" {
		out = map[string]any{"items": []any{}, "page": 1, "limit": 50, "total": 0, "hasMore": false}
		if m.withForm {
			out = map[string]any{"items": []any{map[string]any{"id": "form"}}, "page": 1, "limit": 50, "total": 1, "hasMore": false}
		}
		if m.badPage {
			out = map[string]any{"items": []any{}, "page": 1, "limit": 50, "total": 1, "hasMore": true}
		}
	} else if (path == "/workspaces/w/folders" || path == "/workspaces/x/folders") && r.Method == "GET" {
		items := []any{}
		location := m.location
		if location == "" {
			location = "w"
		}
		listWorkspace := strings.Split(path, "/")[2]
		if m.folder && m.exists && location == listWorkspace {
			items = append(items, map[string]any{"id": "f", "workspaceId": location, "name": m.name, "parentId": m.parent})
		}
		if m.withParent && listWorkspace == "w" {
			items = append(items, map[string]any{"id": "p", "workspaceId": "w", "name": "parent", "parentId": nil})
		}
		if m.withChild && listWorkspace == "w" {
			items = append(items, map[string]any{"id": "c", "workspaceId": "w", "name": "child", "parentId": "f"})
		}
		out = items
	} else if (path == "/workspaces/w" || (m.folder && path == "/workspaces/x")) && r.Method == "GET" {
		if !m.folder && !m.exists {
			status = 404
		} else {
			n := "container"
			if !m.folder {
				n = m.name
			}
			out = map[string]any{"id": strings.TrimPrefix(path, "/workspaces/"), "name": n}
		}
	} else if (path == "/workspaces" || path == "/workspaces/w/folders") && r.Method == "POST" {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		m.exists = true
		m.name = b["name"].(string)
		m.next++
		id := "w"
		out = map[string]any{"id": id, "name": m.name}
		if m.folder {
			id = "f"
			out = map[string]any{"id": id, "name": m.name, "workspaceId": "w", "parentId": nil}
		}
		status = 201
		if m.denyAfterWrite {
			m.denied = true
		}
	} else if ((path == "/workspaces/w" && !m.folder) || (path == "/workspaces/w/folders/f" && m.folder)) && r.Method == "PATCH" {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		m.patchBody = b
		if w, ok := b["workspaceId"].(string); ok {
			m.location = w
		}
		m.name = b["name"].(string)
		if p, ok := b["parentId"]; ok {
			if p == nil {
				m.parent = nil
			} else {
				s := p.(string)
				m.parent = &s
			}
		}
		status = 204
		if m.denyAfterWrite {
			m.denied = true
		}
	} else if ((path == "/workspaces/w" && !m.folder) || (path == "/workspaces/w/folders/f" && m.folder)) && r.Method == "DELETE" {
		m.exists = false
		status = 204
	} else {
		status = 404
	}
	body := ""
	if out != nil {
		b, _ := json.Marshal(out)
		body = string(b)
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}
func workspaceFolderValue(t *testing.T, typ tftypes.Type, folder bool, id any, name any) *tfprotov6.DynamicValue {
	t.Helper()
	var v tftypes.Value
	if name == nil && id == nil {
		v = tftypes.NewValue(typ, nil)
	} else {
		fields := map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, id), "name": tftypes.NewValue(tftypes.String, name)}
		if folder {
			fields["workspace_id"] = tftypes.NewValue(tftypes.String, "w")
			fields["parent_id"] = tftypes.NewValue(tftypes.String, nil)
			fields["allow_children_move"] = tftypes.NewValue(tftypes.Bool, nil)
		}
		v = tftypes.NewValue(typ, fields)
	}
	d, err := tfprotov6.NewDynamicValue(typ, v)
	if err != nil {
		t.Fatal(err)
	}
	return &d
}
func workspaceFolderSetup(t *testing.T, m *workspaceFolderTransport) (tfprotov6.ProviderServer, tftypes.Type, string) {
	t.Helper()
	srv := testharness.Server(m, []func() resource.Resource{provider.NewWorkspaceResource, provider.NewFolderResource}, nil)
	ctx := context.Background()
	s, err := srv.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(s.Diagnostics) > 0 {
		t.Fatalf("schema: %v %v", s, err)
	}
	pt := s.Provider.ValueType()
	cfg, err := tfprotov6.NewDynamicValue(pt, tftypes.NewValue(pt, map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}
	c, err := srv.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &cfg})
	if err != nil || len(c.Diagnostics) > 0 {
		t.Fatalf("configure: %v %v", c, err)
	}
	name := "tally_workspace"
	if m.folder {
		name = "tally_folder"
	}
	return srv, s.ResourceSchemas[name].ValueType(), name
}
func workspaceFolderFields(t *testing.T, typ tftypes.Type, d *tfprotov6.DynamicValue) (string, string) {
	t.Helper()
	v, err := d.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err = v.As(&fields); err != nil {
		t.Fatal(err)
	}
	var id, name string
	if err = fields["id"].As(&id); err != nil {
		t.Fatal(err)
	}
	if err = fields["name"].As(&name); err != nil {
		t.Fatal(err)
	}
	return id, name
}
func TestWorkspaceFolder(t *testing.T) {
	for _, folder := range []bool{false, true} {
		label := "workspace"
		if folder {
			label = "folder"
		}
		t.Run(label, func(t *testing.T) {
			for sequence := 0; sequence < 625; sequence++ {
				m := &workspaceFolderTransport{folder: folder, exists: true, name: "initial"}
				srv, typ, kind := workspaceFolderSetup(t, m)
				ctx := context.Background()
				null := workspaceFolderValue(t, typ, folder, nil, nil)
				var state *tfprotov6.DynamicValue
				managed := false
				expectedExists := true
				expectedName := "initial"
				digits := sequence
				for step := 0; step < 4; step++ {
					op := digits % 5
					digits /= 5
					switch op {
					case 0:
						if !managed && !expectedExists {
							plan := workspaceFolderValue(t, typ, folder, tftypes.UnknownValue, "created")
							res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: null, PlannedState: plan, Config: plan})
							if err != nil || len(res.Diagnostics) > 0 {
								t.Fatalf("seq %d create: %v %v", sequence, res.Diagnostics, err)
							}
							state = res.NewState
							managed = true
							expectedExists = true
							expectedName = "created"
						}
					case 1:
						if managed {
							res, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: state})
							if err != nil || len(res.Diagnostics) > 0 {
								t.Fatalf("seq %d read: %v %v", sequence, res.Diagnostics, err)
							}
							state = res.NewState
						}
					case 2:
						if managed {
							id := "w"
							if folder {
								id = "f"
							}
							plan := workspaceFolderValue(t, typ, folder, id, "renamed")
							res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
							if err != nil || len(res.Diagnostics) > 0 {
								t.Fatalf("seq %d update: %v %v", sequence, res.Diagnostics, err)
							}
							state = res.NewState
							expectedName = "renamed"
						}
					case 3:
						if managed {
							res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: null, Config: null})
							if err != nil || len(res.Diagnostics) > 0 {
								t.Fatalf("seq %d delete: %v %v", sequence, res.Diagnostics, err)
							}
							state = nil
							managed = false
							expectedExists = false
						}
					case 4:
						if !managed && expectedExists {
							id := "w"
							if folder {
								id = "w/f"
							}
							res, err := srv.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: kind, ID: id})
							if err != nil || len(res.Diagnostics) > 0 || len(res.ImportedResources) != 1 {
								t.Fatalf("seq %d import: %v %v", sequence, res, err)
							}
							read, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: res.ImportedResources[0].State})
							if err != nil || len(read.Diagnostics) > 0 {
								t.Fatalf("seq %d import read: %v %v", sequence, read, err)
							}
							state = read.NewState
							managed = true
						}
					}
					if m.exists != expectedExists {
						t.Fatalf("seq %d step %d: unexpected remote existence", sequence, step)
					}
					if managed {
						id, n := workspaceFolderFields(t, typ, state)
						wantID := "w"
						if folder {
							wantID = "f"
						}
						if id != wantID || n != expectedName || !m.exists || m.name != expectedName {
							t.Fatalf("seq %d step %d: got %s %s", sequence, step, id, n)
						}
					}
				}
			}
			m := &workspaceFolderTransport{folder: folder, exists: true, name: "initial"}
			srv, typ, kind := workspaceFolderSetup(t, m)
			id := "w"
			if folder {
				id = "f"
			}
			state := workspaceFolderValue(t, typ, folder, id, "initial")
			m.denied = true
			read, err := srv.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: state})
			if err != nil || len(read.Diagnostics) == 0 || read.NewState == nil {
				t.Fatalf("403 must preserve state: %v %v", read, err)
			}
			got, _ := workspaceFolderFields(t, typ, read.NewState)
			if got != id {
				t.Fatal("403 changed identity")
			}
			m.denied = false
			m.requests = nil
			null := workspaceFolderValue(t, typ, folder, nil, nil)
			invalid := workspaceFolderValue(t, typ, folder, tftypes.UnknownValue, "   ")
			created, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: null, PlannedState: invalid, Config: invalid})
			if err != nil || len(created.Diagnostics) == 0 || len(m.requests) != 0 {
				t.Fatalf("blank name accepted: %v %v", created, err)
			}
			if !folder {
				for _, test := range []struct {
					name              string
					parent, form, bad bool
				}{{"folder", true, false, false}, {"form", false, true, false}, {"missing page", false, false, true}} {
					t.Run(test.name, func(t *testing.T) {
						m.withParent = test.parent
						m.withForm = test.form
						m.badPage = test.bad
						m.requests = nil
						res, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: null, Config: null})
						if err != nil || len(res.Diagnostics) == 0 || !m.exists {
							t.Fatalf("unsafe workspace deletion: %v %v", res, err)
						}
						for _, call := range m.requests {
							if strings.HasPrefix(call, "DELETE ") {
								t.Fatalf("unsafe DELETE: %v", m.requests)
							}
						}
					})
				}
			}
		})
	}
	t.Run("move and deletion guards", func(t *testing.T) {
		ctx := context.Background()
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		makeState := func(parent any) *tfprotov6.DynamicValue {
			v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "w"), "name": tftypes.NewValue(tftypes.String, "initial"), "parent_id": tftypes.NewValue(tftypes.String, parent), "allow_children_move": tftypes.NewValue(tftypes.Bool, nil)})
			d, err := tfprotov6.NewDynamicValue(typ, v)
			if err != nil {
				t.Fatal(err)
			}
			return &d
		}
		state := makeState(nil)
		for _, parent := range []any{"p", nil} {
			plan := makeState(parent)
			m.requests = nil
			m.patchBody = nil
			res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
			if err != nil || len(res.Diagnostics) > 0 {
				t.Fatalf("move: %v %v", res, err)
			}
			if v, ok := m.patchBody["parentId"]; !ok || v != parent {
				t.Fatalf("parentId = %v, want %v", m.patchBody, parent)
			}
			for _, call := range m.requests {
				if strings.HasPrefix(call, "DELETE ") || strings.HasPrefix(call, "POST ") {
					t.Fatalf("move recreated folder: %v", m.requests)
				}
			}
			id, _ := workspaceFolderFields(t, typ, res.NewState)
			if id != "f" {
				t.Fatalf("move changed ID: %s", id)
			}
			state = res.NewState
		}
		for _, invalid := range []string{"f", "missing"} {
			plan := makeState(invalid)
			m.patchBody = nil
			res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
			if err != nil || len(res.Diagnostics) == 0 || m.patchBody != nil {
				t.Fatalf("invalid parent %s accepted: %v %v", invalid, res, err)
			}
		}
		for _, test := range []struct {
			name             string
			child, form, bad bool
		}{{"child", true, false, false}, {"form", false, true, false}, {"missing page", false, false, true}} {
			t.Run(test.name, func(t *testing.T) {
				m.withChild = test.child
				m.withForm = test.form
				m.badPage = test.bad
				m.requests = nil
				null := workspaceFolderValue(t, typ, true, nil, nil)
				res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: null, Config: null})
				if err != nil || len(res.Diagnostics) == 0 || !m.exists {
					t.Fatalf("unsafe deletion accepted: %v %v", res, err)
				}
				for _, call := range m.requests {
					if strings.HasPrefix(call, "DELETE ") {
						t.Fatalf("unsafe DELETE: %v", m.requests)
					}
				}
			})
		}
		for _, id := range []string{"", "w/", "/f", "w/f/extra"} {
			res, err := srv.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: kind, ID: id})
			if err != nil || len(res.Diagnostics) == 0 {
				t.Fatalf("invalid import %q accepted", id)
			}
		}
		m.withChild = false
		m.withForm = false
		m.badPage = false
		m.requests = nil
		v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "x"), "name": tftypes.NewValue(tftypes.String, "initial"), "parent_id": tftypes.NewValue(tftypes.String, nil), "allow_children_move": tftypes.NewValue(tftypes.Bool, nil)})
		plan, err := tfprotov6.NewDynamicValue(typ, v)
		if err != nil {
			t.Fatal(err)
		}
		m.patchBody = nil
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: &plan, Config: &plan})
		if err != nil || len(res.Diagnostics) > 0 || m.location != "x" || m.patchBody["workspaceId"] != "x" {
			t.Fatalf("workspace move: %v %v %v", res, err, m.requests)
		}
		id, _ := workspaceFolderFields(t, typ, res.NewState)
		if id != "f" {
			t.Fatal("workspace move changed ID")
		}
		foundPatch, foundDestination := false, false
		for _, call := range m.requests {
			if call == "PATCH /workspaces/w/folders/f" {
				foundPatch = true
			}
			if call == "GET /workspaces/x/folders" {
				foundDestination = true
			}
			if strings.HasPrefix(call, "POST ") || strings.HasPrefix(call, "DELETE ") {
				t.Fatalf("move recreated folder: %v", m.requests)
			}
		}
		if !foundPatch || !foundDestination {
			t.Fatalf("missing source PATCH or destination read: %v", m.requests)
		}
	})
	t.Run("move with forms requires permission", func(t *testing.T) {
		ctx := context.Background()
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true, withChild: true, withForm: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		value := func(parent any, allow any) *tfprotov6.DynamicValue {
			v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "w"), "name": tftypes.NewValue(tftypes.String, "initial"), "parent_id": tftypes.NewValue(tftypes.String, parent), "allow_children_move": tftypes.NewValue(tftypes.Bool, allow)})
			d, err := tfprotov6.NewDynamicValue(typ, v)
			if err != nil {
				t.Fatal(err)
			}
			return &d
		}
		state := value(nil, nil)
		plan := value("p", nil)
		denied, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
		if err != nil || len(denied.Diagnostics) == 0 || m.patchBody != nil {
			t.Fatalf("move without permission: %v %v", denied, err)
		}
		detail := denied.Diagnostics[0].Detail
		if !strings.Contains(detail, "1 descendant folders") || !strings.Contains(detail, "1 forms") || !strings.Contains(detail, "cannot be verified") {
			t.Fatalf("missing impact details: %s", detail)
		}
		m.withChild = false
		m.patchBody = nil
		denied, err = srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
		if err != nil || len(denied.Diagnostics) == 0 || m.patchBody != nil || !strings.Contains(denied.Diagnostics[0].Detail, "0 descendant folders") || !strings.Contains(denied.Diagnostics[0].Detail, "1 forms") {
			t.Fatalf("form-only move without permission: %v %v", denied, err)
		}
		m.badPage = true
		m.patchBody = nil
		incomplete, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
		if err != nil || len(incomplete.Diagnostics) == 0 || m.patchBody != nil {
			t.Fatalf("incomplete list accepted: %v %v", incomplete, err)
		}
		m.badPage = false
		m.requests = nil
		plan = value("p", true)
		moved, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
		if err != nil || len(moved.Diagnostics) != 0 {
			t.Fatalf("permitted move: %v %v", moved, err)
		}
		id, _ := workspaceFolderFields(t, typ, moved.NewState)
		if id != "f" || m.parent == nil || *m.parent != "p" {
			t.Fatalf("move identity or parent changed: %s %v", id, m.parent)
		}
		foundPatch := false
		for _, call := range m.requests {
			if call == "PATCH /workspaces/w/folders/f" {
				foundPatch = true
			}
			if strings.HasPrefix(call, "POST ") || strings.HasPrefix(call, "DELETE ") {
				t.Fatalf("move recreated folder: %v", m.requests)
			}
		}
		if !foundPatch {
			t.Fatalf("missing PATCH: %v", m.requests)
		}
		m.requests = nil
		null := workspaceFolderValue(t, typ, true, nil, nil)
		deleted, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: moved.NewState, PlannedState: null, Config: null})
		if err != nil || len(deleted.Diagnostics) == 0 || !m.exists {
			t.Fatalf("deletion with form accepted: %v %v", deleted, err)
		}
		for _, call := range m.requests {
			if strings.HasPrefix(call, "DELETE ") {
				t.Fatalf("unsafe DELETE: %v", m.requests)
			}
		}
	})
	t.Run("retain identity after successful write", func(t *testing.T) {
		ctx := context.Background()
		m := &workspaceFolderTransport{folder: true, denyAfterWrite: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		null := workspaceFolderValue(t, typ, true, nil, nil)
		plan := workspaceFolderValue(t, typ, true, tftypes.UnknownValue, "created")
		created, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: null, PlannedState: plan, Config: plan})
		if err != nil || len(created.Diagnostics) == 0 || created.NewState == nil {
			t.Fatalf("create verification failure: %v %v", created, err)
		}
		id, _ := workspaceFolderFields(t, typ, created.NewState)
		if id != "f" {
			t.Fatalf("created ID lost: %s", id)
		}
		m.denied = false
		m.location = ""
		v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "x"), "name": tftypes.NewValue(tftypes.String, "created"), "parent_id": tftypes.NewValue(tftypes.String, nil), "allow_children_move": tftypes.NewValue(tftypes.Bool, nil)})
		dest, err := tfprotov6.NewDynamicValue(typ, v)
		if err != nil {
			t.Fatal(err)
		}
		moved, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: created.NewState, PlannedState: &dest, Config: &dest})
		if err != nil || len(moved.Diagnostics) == 0 || moved.NewState == nil {
			t.Fatalf("move verification failure: %v %v", moved, err)
		}
		s, err := moved.NewState.Unmarshal(typ)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err = s.As(&fields); err != nil {
			t.Fatal(err)
		}
		var wid string
		if err = fields["workspace_id"].As(&wid); err != nil || wid != "x" {
			t.Fatalf("moved workspace lost: %s %v", wid, err)
		}
	})
}
