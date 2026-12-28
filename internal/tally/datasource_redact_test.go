package tally

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestDataSourceRedaction(t *testing.T) {
	for _, tc := range []struct {
		op      Operation
		body    string
		ids     map[string]string
		query   url.Values
		allowed []string
	}{
		{GetSubmission, `{"submission":{"id":"s","locale":"marker-locale","responses":[{"answer":"marker-secret"}],"pdfUrl":"marker-secret"},"questions":[{"id":"q","type":"TEXT","title":"marker-title","unknown":"marker-secret"}]}`, map[string]string{"formId": "f", "submissionId": "s"}, nil, []string{`"id":"s"`}},
		{ListWebhookEvents, `{"page":1,"limit":1,"hasMore":false,"totalNumberOfEvents":1,"events":[{"id":"e","webhookId":"w","payload":{"answer":"marker-secret"},"response":"marker-secret"}]}`, map[string]string{"webhookId": "w"}, url.Values{"page": {"1"}}, []string{`"webhookId":"w"`}},
	} {
		client, err := NewWithTransport(dummyKey, roundTrip(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		var raw json.RawMessage
		if err := client.Do(context.Background(), Request{Operation: tc.op, IDs: tc.ids, Query: tc.query}, &raw); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "marker-secret") || strings.Contains(string(raw), "marker-locale") || strings.Contains(string(raw), "marker-title") {
			t.Fatal("secret retained")
		}
		for _, want := range tc.allowed {
			if !strings.Contains(string(raw), want) {
				t.Fatalf("missing %s", want)
			}
		}
	}
}

func TestDataSourceBlockFilter(t *testing.T) {
	raw := json.RawMessage(`{"uuid":"00000000-0000-4000-8000-000000000001","type":"DIVIDER","groupUuid":"00000000-0000-4000-8000-000000000001","groupType":"DIVIDER","unknown":"marker-secret","payload":{"isHidden":true,"unknown":"marker-secret"}}`)
	filtered, err := FilterBlock(raw)
	if err != nil || strings.Contains(string(filtered), "marker-secret") || !strings.Contains(string(filtered), `"isHidden":true`) {
		t.Fatalf("filtered=%s error=%v", filtered, err)
	}
}

func TestDataSourceMentionDefaultValue(t *testing.T) {
	for _, value := range []string{`{"a":{"b":[1,null]},"c":"d"}`, `[1,"two",{"three":true}]`, `[]`, `{}`, `"text"`, `2`, `false`, `null`} {
		raw := json.RawMessage(`{"uuid":"00000000-0000-4000-8000-000000000001","type":"FORM_TITLE","groupUuid":"00000000-0000-4000-8000-000000000001","groupType":"FORM_TITLE","payload":{"title":"Example","mentions":[{"uuid":"00000000-0000-4000-8000-000000000002","unknown":"marker-secret","field":{"uuid":"00000000-0000-4000-8000-000000000003","type":"INPUT_FIELD","questionType":"INPUT_TEXT","blockGroupUuid":"00000000-0000-4000-8000-000000000003","title":"Field"},"defaultValue":` + value + `}]}}`)
		filtered, err := FilterBlock(raw)
		if err != nil || strings.Contains(string(filtered), "marker-secret") || !strings.Contains(string(filtered), `"defaultValue":`+value) {
			t.Fatalf("value=%s filtered=%s error=%v", value, filtered, err)
		}
	}
}

func TestDataSourceListMetadata(t *testing.T) {
	for _, fail := range []bool{false, true} {
		calls := 0
		client, err := NewWithTransport(dummyKey, roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			body := `{"page":1,"limit":1,"hasMore":true,"totalNumberOfSubmissionsPerFilter":{"all":2,"unknown":"marker-secret"},"questions":[{"id":"q","title":"Title","unknown":"marker-secret"}],"submissions":[{"id":"a","locale":"en","responses":[{"answer":"marker-secret"}]}]}`
			status := 200
			if calls == 2 {
				body = `{"page":2,"limit":1,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":2},"questions":[{"id":"q","title":"Title"}],"submissions":[{"id":"b"}]}`
				if fail {
					status = 500
				}
			}
			return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		items, metadata, err := client.ListWithMetadata(context.Background(), Request{Operation: ListSubmissions, IDs: map[string]string{"formId": "f"}})
		if fail {
			if err == nil || items != nil || metadata != nil {
				t.Fatal("failed list was returned")
			}
			continue
		}
		if err != nil || len(items) != 2 || !strings.Contains(string(metadata), `"all":2`) || strings.Contains(string(metadata), "marker-secret") || strings.Contains(string(metadata), `"questions"`) || strings.Contains(string(metadata), `"locale"`) {
			t.Fatalf("items=%d metadata=%s error=%v", len(items), metadata, err)
		}
	}
}
