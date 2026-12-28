package tally

import (
	"strings"
	"testing"
)

func TestResponseRedaction(t *testing.T) {
	for _, tc := range []struct {
		op    Operation
		input string
	}{
		{GetSubmission, `{"questions":[{"title":"dummy-secret"}],"submission":{"id":"a","responses":[{"answer":"dummy-secret"}],"pdfUrl":"dummy-secret"}}`},
		{ListSubmissions, `{"page":1,"limit":1,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":1},"questions":[{"title":"dummy-secret"}],"submissions":[{"id":"a","responses":[{"answer":"dummy-secret"}],"previewUrl":"dummy-secret"}]}`},
		{ListWebhookEvents, `{"page":1,"limit":1,"hasMore":false,"totalNumberOfEvents":1,"events":[{"id":"a","response":"dummy-secret","payload":{"answer":"dummy-secret"}}]}`},
		{ListWebhooks, `{"page":1,"limit":1,"hasMore":false,"totalCount":1,"webhooks":[{"id":"a","signingSecret":"dummy-secret","httpHeaders":[{"name":"header","value":"dummy-secret"}]}]}`},
		{CreateWebhook, `{"id":"a","signingSecret":"dummy-secret","httpHeaders":[{"name":"header","value":"dummy-secret"}]}`},
		{GetForm, `{"id":"a","settings":{"password":"dummy-secret","theme":"blue"}}`},
	} {
		out, err := redactResponse(tc.op, []byte(tc.input))
		if err != nil || strings.Contains(string(out), "dummy-secret") || !strings.Contains(string(out), `"id":"a"`) {
			t.Fatalf("%s: output=%s error=%v", tc.op, out, err)
		}
	}
}

func TestFormPasswordRedaction(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`{"settings":{"password":null}}`, `"password":null`},
		{`{"settings":{"password":"hidden-value"}}`, `"password":"********"`},
		{`{"settings":{}}`, `"settings":{}`},
	} {
		out, err := redactResponse(GetForm, []byte(tc.input))
		if err != nil || !strings.Contains(string(out), tc.want) || strings.Contains(string(out), "hidden-value") {
			t.Fatal("form password redaction failed")
		}
	}
}

func TestWebhookHeaderPresence(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		absent      bool
	}{
		{`{"webhooks":[{"id":"a"}]}`, `"httpHeaders"`, true},
		{`{"webhooks":[{"id":"a","httpHeaders":null}]}`, `"httpHeaders":null`, false},
		{`{"webhooks":[{"id":"a","httpHeaders":[]}]}`, `"httpHeaders":[]`, false},
	} {
		out, err := redactResponse(ListWebhooks, []byte(tc.input))
		if err != nil || strings.Contains(string(out), tc.want) == tc.absent {
			t.Fatalf("header presence was not retained: %s %v", out, err)
		}
	}
}

func TestWebhookSubscriberPresence(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		absent      bool
	}{
		{`{"webhooks":[{"id":"a"}]}`, `"externalSubscriber"`, true},
		{`{"webhooks":[{"id":"a","externalSubscriber":null}]}`, `"externalSubscriber":null`, false},
		{`{"webhooks":[{"id":"a","externalSubscriber":"s"}]}`, `"externalSubscriber":"s"`, false},
	} {
		out, err := redactResponse(ListWebhooks, []byte(tc.input))
		if err != nil || strings.Contains(string(out), tc.want) == tc.absent {
			t.Fatalf("subscriber presence was not retained: %s %v", out, err)
		}
	}
}
