package tally

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestNullableDropOff(t *testing.T) {
	client, err := NewWithTransport(dummyKey, roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("null")), Request: r}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	var result any
	if err := client.Do(context.Background(), Request{Operation: GetDropOff, IDs: map[string]string{"formId": "form"}, Query: url.Values{"period": {"7d"}}}, &result); err != nil || result != nil {
		t.Fatalf("drop-off: %v, %v", result, err)
	}
	if err := client.Do(context.Background(), Request{Operation: GetMe}, &result); err == nil {
		t.Fatal("unexpected null accepted")
	}
	old := struct{ Count int }{Count: 1}
	if err := client.Do(context.Background(), Request{Operation: GetDropOff, IDs: map[string]string{"formId": "form"}, Query: url.Values{"period": {"7d"}}}, &old); err == nil {
		t.Fatal("null accepted into a non-nullable output")
	}
}

func TestListAfterIDReadsEveryPage(t *testing.T) {
	calls := 0
	client, err := NewWithTransport(dummyKey, roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Get("afterId") != "previous" || r.URL.Query().Get("page") != strconv.Itoa(calls) {
			t.Fatalf("unexpected query: %s", r.URL.RawQuery)
		}
		body := fmt.Sprintf(`{"submissions":[{"id":"s%d"}],"page":%d,"limit":1,"totalNumberOfSubmissionsPerFilter":{"all":10},"hasMore":%t}`, calls, calls, calls < 2)
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	items, err := client.List(context.Background(), Request{Operation: ListSubmissions, IDs: map[string]string{"formId": "form"}, Query: url.Values{"afterId": {"previous"}}})
	if err != nil || len(items) != 2 || calls != 2 {
		t.Fatalf("items=%v error=%v calls=%d", items, err, calls)
	}
}
