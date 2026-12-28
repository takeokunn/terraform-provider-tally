package tally

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const dummyKey = "dummy-secret-value"

type roundTrip func(*http.Request) (*http.Response, error)

type redirectRoundTrip func(*http.Request) (*http.Response, error)

func (f redirectRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != "api.tally.so" || r.Header.Get("Authorization") != "Bearer "+dummyKey {
		return nil, fmt.Errorf("unexpected request destination or authentication")
	}
	return f(r)
}

func TestExpectedStatus(t *testing.T) {
	for _, tc := range []struct {
		status, expected int
		fail             bool
	}{{204, 204, false}, {200, 204, true}, {200, 0, false}, {201, 204, true}} {
		client, err := NewWithTransport(dummyKey, roundTrip(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		err = client.Do(context.Background(), Request{Operation: DeleteInvite, IDs: map[string]string{"organizationId": "org1", "inviteId": "invite1"}, ExpectedStatus: tc.expected}, nil)
		if (err != nil) != tc.fail {
			t.Fatalf("status %d expected %d: %v", tc.status, tc.expected, err)
		}
	}
}

func TestDeleteFormStatus(t *testing.T) {
	for _, status := range []int{200, 201, 202, 204, 205} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			client, err := NewWithTransport(dummyKey, roundTrip(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			err = client.Do(context.Background(), Request{Operation: DeleteForm, IDs: map[string]string{"formId": "form1"}}, nil)
			if (err == nil) != (status == http.StatusNoContent) {
				t.Fatalf("status %d: %v", status, err)
			}
		})
	}
}

func TestTransport(t *testing.T) {
	const secret = dummyKey
	for _, http2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("TLS server HTTP2=%t", http2), func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.TLS == nil || r.Host != "api.tally.so" || r.ProtoMajor != 1 || r.Header.Get("Authorization") != "Bearer "+secret {
					t.Errorf("unexpected protocol or authorization: %s", r.Proto)
				}
				_, _ = io.WriteString(w, `{"id":"test"}`)
			}))
			server.EnableHTTP2 = http2
			server.StartTLS()
			defer server.Close()
			client, err := New(secret)
			if err != nil {
				t.Fatal(err)
			}
			transport := client.http.Transport.(*http.Transport)
			transport.Proxy = nil
			if transport.TLSClientConfig == nil {
				transport.TLSClientConfig = &tls.Config{}
			}
			transport.TLSClientConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
			host, _, err := net.SplitHostPort(server.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			transport.TLSClientConfig.ServerName = host
			transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
			}
			var result struct {
				ID string `json:"id"`
			}
			if err := client.Do(context.Background(), Request{Operation: GetMe}, &result); err != nil || result.ID != "test" {
				t.Fatalf("request failed: id=%q error=%v", result.ID, err)
			}
		})
	}
	t.Run("TLS rejects untrusted certificate", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls.Add(1)
			_, _ = io.WriteString(w, `{"id":"test"}`)
		}))
		defer server.Close()
		client, err := New(secret)
		if err != nil {
			t.Fatal(err)
		}
		transport := client.http.Transport.(*http.Transport)
		transport.Proxy = nil
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{}
		}
		host, _, err := net.SplitHostPort(server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		transport.TLSClientConfig.ServerName = host
		transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		}
		var transportErr error
		client.http.Transport = redirectRoundTrip(func(r *http.Request) (*http.Response, error) {
			response, err := transport.RoundTrip(r)
			transportErr = err
			return response, err
		})
		var result struct {
			ID string `json:"id"`
		}
		err = client.Do(context.Background(), Request{Operation: GetMe}, &result)
		classified, ok := err.(*Error)
		var unknownAuthority x509.UnknownAuthorityError
		if !ok || classified.Kind != Transport || !errors.As(transportErr, &unknownAuthority) || calls.Load() != 0 {
			t.Fatalf("untrusted certificate: calls=%d error=%v", calls.Load(), err)
		}
	})
	calls := 0
	transport := redirectRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "api.tally.so" || r.Header.Get("Authorization") != "Bearer "+secret {
			t.Fatal("incorrect destination or authentication")
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader(secret)), Request: r}, nil
	})
	if _, err := NewWithTransport(" ", transport); err == nil || calls != 0 {
		t.Fatal("empty credentials accepted")
	}
	client, err := NewWithTransport(secret, transport)
	if err != nil {
		t.Fatal(err)
	}
	err = client.Do(context.Background(), Request{Operation: GetMe}, nil)
	if err == nil || strings.Contains(err.Error(), secret) || calls != 1 {
		t.Fatalf("redirect or secret handling failed: calls=%d error=%v", calls, err)
	}
	for _, op := range []Operation{DeleteOrganizationUser, DeleteSubmission, RetryWebhookEvent, "unknown"} {
		if err := client.Do(context.Background(), Request{Operation: op}, nil); err == nil {
			t.Fatalf("operation %q accepted", op)
		}
	}
	if calls != 1 {
		t.Fatal("excluded operation was sent")
	}
	if err := client.Do(context.Background(), Request{Operation: GetForm, IDs: map[string]string{"formId": "../bad"}}, nil); err == nil || calls != 1 {
		t.Fatal("invalid identifier accepted")
	}
	if err := client.Do(context.Background(), Request{Operation: GetMetrics, Query: url.Values{"period": {"all"}}}, nil); err == nil || calls != 1 {
		t.Fatal("analytics without a form ID accepted")
	}
	if err := client.Do(context.Background(), Request{Operation: CreateWorkspace, Body: map[string]any{"name": 42}}, nil); err == nil || calls != 1 {
		t.Fatal("invalid body type accepted")
	}
	if err := client.Do(context.Background(), Request{Operation: ListForms, Query: url.Values{"page": {"not-a-number"}}}, nil); err == nil || calls != 1 {
		t.Fatal("invalid query type accepted")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.Do(canceled, Request{Operation: GetMe}, nil); err == nil || calls != 1 {
		t.Fatal("canceled operation was sent")
	}
	t.Run("errors are not retried", func(t *testing.T) {
		operations := []struct {
			method  string
			request Request
		}{
			{http.MethodGet, Request{Operation: GetMe}},
			{http.MethodPost, Request{Operation: CreateWorkspace, Body: map[string]any{"name": "example"}}},
			{http.MethodPatch, Request{Operation: UpdateWorkspace, IDs: map[string]string{"workspaceId": "test-id"}, Body: map[string]any{"name": "example"}}},
			{http.MethodDelete, Request{Operation: DeleteWorkspace, IDs: map[string]string{"workspaceId": "test-id"}}},
		}
		failures := []struct {
			name   string
			status int
			kind   ErrorKind
		}{
			{"429", http.StatusTooManyRequests, RateLimited},
			{"500", http.StatusInternalServerError, Server},
			{"transport", 0, Transport},
		}
		for _, operation := range operations {
			for _, failure := range failures {
				t.Run(operation.method+"/"+failure.name, func(t *testing.T) {
					calls := 0
					client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
						calls++
						if r.Method != operation.method {
							t.Errorf("method = %s", r.Method)
						}
						if failure.status == 0 {
							return nil, errors.New("transport failed: " + secret)
						}
						return &http.Response{StatusCode: failure.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
					}))
					if err != nil {
						t.Fatal(err)
					}
					err = client.Do(context.Background(), operation.request, nil)
					classified, ok := err.(*Error)
					if !ok || classified.Kind != failure.kind || calls != 1 || strings.Contains(err.Error(), secret) {
						t.Fatalf("calls=%d error=%v", calls, err)
					}
				})
			}
		}
	})
	t.Run("request and operation deadlines", func(t *testing.T) {
		ctx, cancel := OperationContext(context.Background())
		defer cancel()
		deadline, ok := ctx.Deadline()
		remaining := time.Until(deadline)
		if !ok || remaining < 119*time.Second || remaining > 120*time.Second {
			t.Fatalf("operation deadline remaining = %v, present = %v", remaining, ok)
		}
		calls := 0
		client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			deadline, ok := r.Context().Deadline()
			remaining := time.Until(deadline)
			if !ok || remaining <= 20*time.Second || remaining > 30*time.Second {
				t.Errorf("request deadline remaining = %v, present = %v", remaining, ok)
			}
			return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		if client.http.Timeout != 30*time.Second {
			t.Fatalf("HTTP client timeout = %v", client.http.Timeout)
		}
		client.http.Timeout = 0
		if err := client.Do(context.Background(), Request{Operation: GetMe}, nil); err != nil || calls != 1 {
			t.Fatalf("calls=%d error=%v", calls, err)
		}
	})
	t.Run("error kinds", func(t *testing.T) {
		for _, tc := range []struct {
			status int
			kind   ErrorKind
		}{{401, Forbidden}, {403, Forbidden}, {404, NotFound}, {429, RateLimited}, {500, Server}, {400, HTTP}} {
			client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(secret)), Request: r}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			err = client.Do(context.Background(), Request{Operation: GetMe}, nil)
			classified, ok := err.(*Error)
			if !ok || classified.Kind != tc.kind || strings.Contains(err.Error(), secret) {
				t.Fatalf("status=%d error=%v", tc.status, err)
			}
		}
	})
	t.Run("malformed response", func(t *testing.T) {
		client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("null")), Request: r}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		var output map[string]any
		err = client.Do(context.Background(), Request{Operation: GetMe}, &output)
		classified, ok := err.(*Error)
		if !ok || classified.Kind != Malformed {
			t.Fatalf("error=%v", err)
		}
	})
	t.Run("pagination", func(t *testing.T) {
		t.Run("operation deadline spans pages", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := time.Now()
				calls := 0
				client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
					calls++
					timer := time.NewTimer(25 * time.Second)
					defer timer.Stop()
					select {
					case <-r.Context().Done():
						return nil, r.Context().Err()
					case <-timer.C:
					}
					body := fmt.Sprintf(`{"items":[{"id":"%d"}],"page":%d,"limit":1,"total":5,"hasMore":%t}`, calls, calls, calls < 5)
					return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
				}))
				if err != nil {
					t.Fatal(err)
				}
				items, err := client.List(context.Background(), Request{Operation: ListForms})
				classified, ok := err.(*Error)
				if !ok || classified.Kind != Transport || items != nil || calls != 5 || time.Since(started) != 120*time.Second {
					t.Fatalf("calls=%d items=%v elapsed=%v error=%v", calls, items, time.Since(started), err)
				}
			})
		})
		t.Run("second page error discards partial results", func(t *testing.T) {
			calls := 0
			client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Query().Get("page") != fmt.Sprint(calls) {
					t.Errorf("unexpected page")
				}
				status := http.StatusOK
				body := `{"items":[{"id":"a"}],"page":1,"limit":1,"total":2,"hasMore":true}`
				if calls == 2 {
					status = http.StatusInternalServerError
					body = ""
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			items, err := client.List(context.Background(), Request{Operation: ListForms})
			classified, ok := err.(*Error)
			if !ok || classified.Kind != Server || calls != 2 || items != nil {
				t.Fatalf("calls=%d items=%v error=%v", calls, items, err)
			}
		})
		for _, test := range []struct {
			name, second string
			wantError    bool
		}{
			{"complete", `{"items":[{"id":"b"}],"page":2,"limit":1,"total":2,"hasMore":false}`, false},
			{"repeated item", `{"items":[{"id":"a"}],"page":2,"limit":1,"total":2,"hasMore":false}`, true},
			{"repeated page", `{"items":[{"id":"b"}],"page":1,"limit":1,"total":2,"hasMore":false}`, true},
			{"missing item", `{"items":[],"page":2,"limit":1,"total":2,"hasMore":false}`, true},
			{"changed total", `{"items":[{"id":"b"}],"page":2,"limit":1,"total":3,"hasMore":false}`, true},
		} {
			t.Run(test.name, func(t *testing.T) {
				count := 0
				client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
					count++
					body := `{"items":[{"id":"a"}],"page":1,"limit":1,"total":2,"hasMore":true}`
					if count == 2 {
						body = test.second
					}
					return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
				}))
				if err != nil {
					t.Fatal(err)
				}
				items, err := client.List(context.Background(), Request{Operation: ListForms})
				if (err != nil) != test.wantError || count != 2 || (test.wantError && items != nil) {
					t.Fatalf("count=%d items=%v err=%v", count, items, err)
				}
			})
		}
		t.Run("page limit", func(t *testing.T) {
			count := 0
			client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
				count++
				body := fmt.Sprintf(`{"items":[{"id":"%d"}],"page":%d,"limit":1,"total":101,"hasMore":true}`, count, count)
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			items, err := client.List(context.Background(), Request{Operation: ListForms})
			if err == nil || items != nil || count != 100 {
				t.Fatalf("count=%d items=%v error=%v", count, items, err)
			}
		})
	})
	t.Run("operation table", func(t *testing.T) {
		count := 0
		var sent []string
		client, err := NewWithTransport(secret, roundTrip(func(r *http.Request) (*http.Response, error) {
			count++
			sent = append(sent, r.Method+" "+r.URL.Path)
			return &http.Response{StatusCode: 204, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		allowed, excluded := 0, 0
		for name, op := range operations {
			ids := map[string]string{}
			for _, field := range placeholder.FindAllStringSubmatch(op.path, -1) {
				ids[field[1]] = "test-id"
			}
			query := url.Values{}
			var body any
			switch name {
			case GetMetrics, GetVisits, GetSubmissionAnalytics, GetDimensions, GetDropOff:
				query.Set("period", "7d")
			case CreateWorkspace, UpdateWorkspace, CreateFolder:
				body = map[string]any{"name": "example"}
			case UpdateFolder, UpdateForm, UpdateQuestion:
				body = map[string]any{}
			case CreateForm:
				body = map[string]any{"status": "DRAFT", "blocks": []any{}}
			case UpdateBlocks:
				body = map[string]any{"blocks": []any{}}
			case CreateInvite:
				body = map[string]any{"workspaceIds": []string{"test-id"}, "emails": "test@example.invalid"}
			case CreateWebhook:
				body = map[string]any{"formId": "test-id", "url": "https://example.invalid", "eventTypes": []string{"FORM_RESPONSE"}}
			case UpdateWebhook:
				body = map[string]any{"url": "https://example.invalid", "eventTypes": []string{"FORM_RESPONSE"}, "isEnabled": true}
			}
			err := client.Do(context.Background(), Request{Operation: name, IDs: ids, Query: query, Body: body}, nil)
			if op.excluded {
				excluded++
				if err == nil {
					t.Errorf("excluded %s accepted", name)
				}
			} else {
				allowed++
				if err != nil {
					t.Errorf("%s: %v", name, err)
				}
			}
		}
		if allowed != 35 || excluded != 3 || count != 35 {
			t.Fatal(fmt.Sprintf("allowed=%d excluded=%d sent=%d", allowed, excluded, count))
		}
		expected := strings.Split(`GET /forms
POST /forms
GET /forms/test-id
PATCH /forms/test-id
DELETE /forms/test-id
GET /users/me
GET /workspaces
POST /workspaces
GET /workspaces/test-id
PATCH /workspaces/test-id
DELETE /workspaces/test-id
GET /workspaces/test-id/folders
POST /workspaces/test-id/folders
PATCH /workspaces/test-id/folders/test-id
DELETE /workspaces/test-id/folders/test-id
GET /organizations/test-id/users
GET /organizations/test-id/invites
POST /organizations/test-id/invites
DELETE /organizations/test-id/invites/test-id
GET /forms/test-id/questions
PATCH /forms/test-id/questions/test-id
GET /forms/test-id/blocks
PATCH /forms/test-id/blocks
GET /forms/test-id/submissions
GET /forms/test-id/submissions/test-id
GET /forms/test-id/analytics/metrics
GET /forms/test-id/analytics/visits
GET /forms/test-id/analytics/submissions
GET /forms/test-id/analytics/dimensions
GET /forms/test-id/analytics/drop-off
GET /webhooks
POST /webhooks
PATCH /webhooks/test-id
DELETE /webhooks/test-id
GET /webhooks/test-id/events`, "\n")
		sort.Strings(sent)
		sort.Strings(expected)
		if strings.Join(sent, "\n") != strings.Join(expected, "\n") {
			t.Fatalf("sent operations differ: %v", sent)
		}
	})
}
