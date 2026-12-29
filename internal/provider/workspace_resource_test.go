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
	folder           bool
	exists           bool
	name             string
	parent           *string
	withParent       bool
	withChild        bool
	withGrandchild   bool
	withForm         bool
	badPage          bool
	patchBody        map[string]any
	location         string
	denyAfterWrite   bool
	next             int
	denied           bool
	failFolders      bool
	failPost         bool
	wrongWorkspaceID bool
	ignorePatch      bool
	ignoreDelete     bool
	denyOtherList    bool
	missingSource    bool
	requests         []string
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
		if m.withForm && r.URL.Query().Get("workspaceIds") == "w" {
			out = map[string]any{"items": []any{map[string]any{"id": "form"}}, "page": 1, "limit": 50, "total": 1, "hasMore": false}
		}
		if m.badPage {
			out = map[string]any{"items": []any{}, "page": 1, "limit": 50, "total": 1, "hasMore": true}
		}
	} else if path == "/workspaces" && r.Method == "GET" {
		items := []any{map[string]any{"id": "w", "name": "container"}, map[string]any{"id": "x", "name": "container"}}
		out = map[string]any{"items": items, "page": 1, "limit": 50, "total": 2, "hasMore": false}
	} else if m.denyOtherList && path == "/workspaces/x/folders" {
		status = 403
	} else if m.missingSource && (path == "/workspaces/w" || path == "/workspaces/w/folders") && r.Method == "GET" {
		status = 404
	} else if m.failFolders && path == "/workspaces/w/folders" && r.Method == "GET" {
		status = 403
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
		if m.withGrandchild && listWorkspace == "w" {
			items = append(items, map[string]any{"id": "g", "workspaceId": "w", "name": "grandchild", "parentId": "c"})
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
			if m.wrongWorkspaceID {
				out = map[string]any{"id": "other", "name": n}
			}
		}
	} else if m.failPost && r.Method == "POST" {
		status = 500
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
	} else if ((path == "/workspaces/w" && !m.folder) || (m.folder && (path == "/workspaces/w/folders/f" || path == "/workspaces/x/folders/f"))) && r.Method == "PATCH" {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		m.patchBody = b
		if m.ignorePatch {
			return &http.Response{StatusCode: 204, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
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
		m.exists = m.ignoreDelete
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
		fields := map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, id), "name": tftypes.NewValue(tftypes.String, name), "creation_unverified": tftypes.NewValue(tftypes.Bool, nil)}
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
			m.name = "renamed outside"
			refreshed, err := srv.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: state})
			if err != nil || len(refreshed.Diagnostics) > 0 {
				t.Fatalf("refresh after external rename: %v %v", refreshed, err)
			}
			if got, name := workspaceFolderFields(t, typ, refreshed.NewState); got != id || name != m.name {
				t.Fatalf("external rename not reflected: got %s %q", got, name)
			}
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
			v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "w"), "name": tftypes.NewValue(tftypes.String, "initial"), "parent_id": tftypes.NewValue(tftypes.String, parent), "allow_children_move": tftypes.NewValue(tftypes.Bool, nil), "creation_unverified": tftypes.NewValue(tftypes.Bool, nil)})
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
		v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "x"), "name": tftypes.NewValue(tftypes.String, "initial"), "parent_id": tftypes.NewValue(tftypes.String, nil), "allow_children_move": tftypes.NewValue(tftypes.Bool, nil), "creation_unverified": tftypes.NewValue(tftypes.Bool, nil)})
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
			v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "w"), "name": tftypes.NewValue(tftypes.String, "initial"), "parent_id": tftypes.NewValue(tftypes.String, parent), "allow_children_move": tftypes.NewValue(tftypes.Bool, allow), "creation_unverified": tftypes.NewValue(tftypes.Bool, nil)})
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
		m.patchBody = nil
		incomplete, err = srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: value("p", true)})
		if err != nil || len(incomplete.Diagnostics) == 0 || m.patchBody != nil {
			t.Fatalf("permitted move without a complete impact list: %v %v", incomplete, err)
		}
		m.badPage = false
		m.withChild = true
		m.requests = nil
		moved, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: value("p", true)})
		if err != nil || len(moved.Diagnostics) != 1 || moved.Diagnostics[0].Severity != tfprotov6.DiagnosticSeverityWarning {
			t.Fatalf("permitted move: %v %v", moved, err)
		}
		warning := moved.Diagnostics[0].Detail
		if !strings.Contains(warning, "1 descendant folders") || !strings.Contains(warning, "1 forms") || !strings.Contains(warning, "cannot be verified") {
			t.Fatalf("missing impact warning: %s", warning)
		}
		m.withChild = false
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
		v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, "f"), "workspace_id": tftypes.NewValue(tftypes.String, "x"), "name": tftypes.NewValue(tftypes.String, "created"), "parent_id": tftypes.NewValue(tftypes.String, nil), "allow_children_move": tftypes.NewValue(tftypes.Bool, nil), "creation_unverified": tftypes.NewValue(tftypes.Bool, nil)})
		dest, err := tfprotov6.NewDynamicValue(typ, v)
		if err != nil {
			t.Fatal(err)
		}
		refused, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: created.NewState, PlannedState: &dest, Config: &dest})
		if err != nil || !strings.Contains(formResourceTestDiagnosticText(refused.Diagnostics), "is not updated") {
			t.Fatalf("unverified folder was updated: %v %v", refused, err)
		}
		// The state after terraform import has no mark.
		imported := workspaceFolderValue(t, typ, true, "f", "created")
		moved, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: imported, PlannedState: &dest, Config: &dest})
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
		if err = fields["workspace_id"].As(&wid); err != nil || wid != "w" || m.location != "x" {
			t.Fatalf("unverified move changed state: state=%s actual=%s error=%v", wid, m.location, err)
		}
		if err = fields["id"].As(&id); err != nil || id != "f" {
			t.Fatalf("folder ID lost: %s %v", id, err)
		}
	})
	t.Run("regression cases", workspaceFolderRegressionCases)
}

func workspaceFolderRegressionCases(t *testing.T) {
	ctx := context.Background()
	folderValue := func(t *testing.T, typ tftypes.Type, workspace string, parent any, allow any, id any, name string) *tfprotov6.DynamicValue {
		t.Helper()
		v := tftypes.NewValue(typ, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, id), "workspace_id": tftypes.NewValue(tftypes.String, workspace), "name": tftypes.NewValue(tftypes.String, name), "parent_id": tftypes.NewValue(tftypes.String, parent), "allow_children_move": tftypes.NewValue(tftypes.Bool, allow), "creation_unverified": tftypes.NewValue(tftypes.Bool, nil)})
		d, err := tfprotov6.NewDynamicValue(typ, v)
		if err != nil {
			t.Fatal(err)
		}
		return &d
	}
	noRequest := func(t *testing.T, m *workspaceFolderTransport, method string) {
		t.Helper()
		for _, call := range m.requests {
			if strings.HasPrefix(call, method+" ") {
				t.Fatalf("unexpected %s: %v", method, m.requests)
			}
		}
	}
	t.Run("child only blocks move", func(t *testing.T) {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true, withChild: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		state := folderValue(t, typ, "w", nil, nil, "f", "initial")
		plan := folderValue(t, typ, "w", "p", nil, "f", "initial")
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
		if err != nil || len(res.Diagnostics) == 0 {
			t.Fatalf("child-only move accepted: %v %v", res, err)
		}
		noRequest(t, m, "PATCH")
	})
	for _, folder := range []bool{false, true} {
		label := "workspace"
		if folder {
			label = "folder"
		}
		t.Run("delete checks forms in "+label, func(t *testing.T) {
			m := &workspaceFolderTransport{folder: folder, exists: true, name: "initial", withForm: true}
			srv, typ, kind := workspaceFolderSetup(t, m)
			id := "w"
			if folder {
				id = "f"
			}
			state := workspaceFolderValue(t, typ, folder, id, "initial")
			null := workspaceFolderValue(t, typ, folder, nil, nil)
			res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: null, Config: null})
			if err != nil || len(res.Diagnostics) == 0 || !m.exists {
				t.Fatalf("delete with forms accepted: %v %v", res, err)
			}
			noRequest(t, m, "DELETE")
		})
	}
	t.Run("move checks source forms", func(t *testing.T) {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withForm: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		state := folderValue(t, typ, "w", nil, nil, "f", "initial")
		plan := folderValue(t, typ, "x", nil, nil, "f", "initial")
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: plan, Config: plan})
		if err != nil || len(res.Diagnostics) == 0 {
			t.Fatalf("move with source forms accepted: %v %v", res, err)
		}
		noRequest(t, m, "PATCH")
	})
	t.Run("folder list failure blocks workspace deletion", func(t *testing.T) {
		m := &workspaceFolderTransport{exists: true, name: "initial", failFolders: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		state := workspaceFolderValue(t, typ, false, "w", "initial")
		null := workspaceFolderValue(t, typ, false, nil, nil)
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: null, Config: null})
		if err != nil || len(res.Diagnostics) == 0 || !m.exists {
			t.Fatalf("delete after folder-list failure: %v %v", res, err)
		}
		noRequest(t, m, "DELETE")
	})
	t.Run("workspace read rejects different identity", func(t *testing.T) {
		m := &workspaceFolderTransport{exists: true, name: "initial", wrongWorkspaceID: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		state := workspaceFolderValue(t, typ, false, "w", "initial")
		res, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: state})
		if err != nil || len(res.Diagnostics) == 0 || res.NewState == nil {
			t.Fatalf("mismatched identity accepted: %v %v", res, err)
		}
		id, _ := workspaceFolderFields(t, typ, res.NewState)
		if id != "w" {
			t.Fatalf("identity changed to %q", id)
		}
	})
	for _, folder := range []bool{false, true} {
		label := "workspace"
		if folder {
			label = "folder"
		}
		t.Run("failed "+label+" creation is not retried", func(t *testing.T) {
			m := &workspaceFolderTransport{folder: folder, failPost: true}
			srv, typ, kind := workspaceFolderSetup(t, m)
			null := workspaceFolderValue(t, typ, folder, nil, nil)
			plan := workspaceFolderValue(t, typ, folder, tftypes.UnknownValue, "created")
			res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: null, PlannedState: plan, Config: plan})
			if err != nil || len(res.Diagnostics) == 0 {
				t.Fatalf("failed POST accepted: %v %v", res, err)
			}
			count := 0
			for _, call := range m.requests {
				if strings.HasPrefix(call, "POST ") {
					count++
				}
			}
			if count != 1 || m.exists {
				t.Fatalf("POST count=%d exists=%v calls=%v", count, m.exists, m.requests)
			}
			if res.NewState != nil {
				v, err := res.NewState.Unmarshal(typ)
				if err != nil || !v.IsNull() {
					t.Fatalf("failed create left state: %v %v", v, err)
				}
			}
		})
	}
	t.Run("move plans never replace", func(t *testing.T) {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		prior := folderValue(t, typ, "w", nil, nil, "f", "initial")
		for _, target := range []struct {
			workspace string
			parent    any
		}{{"w", "p"}, {"x", nil}} {
			proposed := folderValue(t, typ, target.workspace, target.parent, nil, tftypes.UnknownValue, "initial")
			config := folderValue(t, typ, target.workspace, target.parent, nil, nil, "initial")
			res, err := srv.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: kind, PriorState: prior, ProposedNewState: proposed, Config: config})
			if err != nil || len(res.Diagnostics) != 0 || len(res.RequiresReplace) != 0 {
				t.Fatalf("move requires replacement: %v %v", res, err)
			}
			id, _ := workspaceFolderFields(t, typ, res.PlannedState)
			if id != "f" {
				t.Fatalf("move plan changed ID: %q", id)
			}
		}
	})
	for _, folder := range []bool{false, true} {
		label, id := "workspace", "w"
		if folder {
			label, id = "folder", "f"
		}
		t.Run(label+" rename plan preserves ID", func(t *testing.T) {
			m := &workspaceFolderTransport{folder: folder, exists: true, name: "initial"}
			srv, typ, kind := workspaceFolderSetup(t, m)
			prior := workspaceFolderValue(t, typ, folder, id, "initial")
			proposed := workspaceFolderValue(t, typ, folder, tftypes.UnknownValue, "renamed")
			config := workspaceFolderValue(t, typ, folder, nil, "renamed")
			res, err := srv.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: kind, PriorState: prior, ProposedNewState: proposed, Config: config})
			if err != nil || len(res.Diagnostics) != 0 || len(res.RequiresReplace) != 0 {
				t.Fatalf("rename plan: %v %v", res, err)
			}
			got, _ := workspaceFolderFields(t, typ, res.PlannedState)
			if got != id {
				t.Fatalf("rename plan changed ID: %q", got)
			}
		})
	}
	t.Run("read after moving to root clears parent", func(t *testing.T) {
		parent := "p"
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true, parent: &parent}
		srv, typ, kind := workspaceFolderSetup(t, m)
		prior := folderValue(t, typ, "w", "p", nil, "f", "initial")
		plan := folderValue(t, typ, "w", nil, nil, "f", "initial")
		updated, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
		if err != nil || len(updated.Diagnostics) != 0 {
			t.Fatalf("move to root: %v %v", updated, err)
		}
		read, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: prior})
		if err != nil || len(read.Diagnostics) != 0 {
			t.Fatalf("read after root move: %v %v", read, err)
		}
		v, err := read.NewState.Unmarshal(typ)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err = v.As(&fields); err != nil {
			t.Fatal(err)
		}
		if !fields["parent_id"].IsNull() {
			t.Fatalf("parent survived root move: %v", fields["parent_id"])
		}
	})
	for _, folder := range []bool{false, true} {
		label := "workspace"
		if folder {
			label = "folder"
		}
		t.Run("unapplied "+label+" PATCH fails verification", func(t *testing.T) {
			m := &workspaceFolderTransport{folder: folder, exists: true, name: "initial", ignorePatch: true}
			srv, typ, kind := workspaceFolderSetup(t, m)
			id := "w"
			if folder {
				id = "f"
			}
			prior := workspaceFolderValue(t, typ, folder, id, "initial")
			plan := workspaceFolderValue(t, typ, folder, id, "renamed")
			res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
			if err != nil || len(res.Diagnostics) == 0 || m.patchBody == nil {
				t.Fatalf("unapplied PATCH accepted: %v %v", res, err)
			}
		})
	}
	t.Run("unapplied folder parent PATCH fails verification", func(t *testing.T) {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true, ignorePatch: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		prior := folderValue(t, typ, "w", nil, nil, "f", "initial")
		plan := folderValue(t, typ, "w", "p", nil, "f", "initial")
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
		if err != nil || len(res.Diagnostics) == 0 || m.patchBody == nil {
			t.Fatalf("unapplied parent PATCH accepted: %v %v", res, err)
		}
		if m.parent != nil {
			t.Fatalf("mock unexpectedly changed parent: %v", m.parent)
		}
	})
	t.Run("descendant cannot become parent even with permission", func(t *testing.T) {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withChild: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		prior := folderValue(t, typ, "w", nil, nil, "f", "initial")
		plan := folderValue(t, typ, "w", "c", true, "f", "initial")
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
		if err != nil || len(res.Diagnostics) == 0 {
			t.Fatalf("descendant parent accepted: %v %v", res, err)
		}
		noRequest(t, m, "PATCH")
	})
	t.Run("grandchild cannot become parent even with permission", func(t *testing.T) {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withChild: true, withGrandchild: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		prior := folderValue(t, typ, "w", nil, nil, "f", "initial")
		plan := folderValue(t, typ, "w", "g", true, "f", "initial")
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
		if err != nil || len(res.Diagnostics) == 0 {
			t.Fatalf("grandchild parent accepted: %v %v", res, err)
		}
		noRequest(t, m, "PATCH")
	})
	t.Run("parent must belong to destination workspace", func(t *testing.T) {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		prior := folderValue(t, typ, "w", nil, nil, "f", "initial")
		plan := folderValue(t, typ, "x", "p", true, "f", "initial")
		res, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
		if err != nil || len(res.Diagnostics) == 0 {
			t.Fatalf("source parent accepted in destination: %v %v", res, err)
		}
		noRequest(t, m, "PATCH")
	})
}
