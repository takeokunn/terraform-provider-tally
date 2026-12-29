package tally

import (
	"net/url"
	"testing"
)

func TestQueryValidation(t *testing.T) {
	for _, tc := range []struct {
		op    Operation
		query url.Values
		valid bool
	}{
		{ListForms, url.Values{"page": {"1"}, "workspaceIds": {"abc", "def"}}, true},
		{ListForms, url.Values{"page": {"bad"}}, false},
		{ListForms, url.Values{"page": {"0"}}, false},
		{ListWebhooks, url.Values{"limit": {"101"}}, false},
		{GetMetrics, nil, false},
		{GetMetrics, url.Values{"period": {"7d"}}, true},
		{GetMetrics, url.Values{"period": {"week"}}, false},
		{GetMe, url.Values{"unrecognized": {"value"}}, false},
		{GetMe, url.Values{"timezone": {"Asia/Tokyo"}}, false},
	} {
		if got := validQuery(tc.op, tc.query); got != tc.valid {
			t.Errorf("%s %v: got %v", tc.op, tc.query, got)
		}
	}
}
