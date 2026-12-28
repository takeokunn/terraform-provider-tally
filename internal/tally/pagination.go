package tally

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

type page struct {
	Items               []json.RawMessage `json:"items"`
	Webhooks            []json.RawMessage `json:"webhooks"`
	Events              []json.RawMessage `json:"events"`
	Submissions         []json.RawMessage `json:"submissions"`
	Page                *int              `json:"page"`
	Limit               *int              `json:"limit"`
	Total               *int              `json:"total"`
	TotalCount          *int              `json:"totalCount"`
	TotalNumberOfEvents *int              `json:"totalNumberOfEvents"`
	SubmissionTotals    *struct {
		All       *int `json:"all"`
		Completed *int `json:"completed"`
		Partial   *int `json:"partial"`
	} `json:"totalNumberOfSubmissionsPerFilter"`
	HasMore *bool `json:"hasMore"`
}

func (c *Client) List(ctx context.Context, req Request) ([]json.RawMessage, error) {
	return c.list(ctx, req, nil)
}

func (c *Client) ListWithMetadata(ctx context.Context, req Request) ([]json.RawMessage, json.RawMessage, error) {
	var first json.RawMessage
	items, err := c.list(ctx, req, &first)
	if err != nil {
		return nil, nil, err
	}
	return items, first, nil
}

func (c *Client) list(ctx context.Context, req Request, first *json.RawMessage) ([]json.RawMessage, error) {
	if req.Query.Get("page") != "" {
		return nil, &Error{Kind: Invalid}
	}
	switch req.Operation {
	case ListForms, ListWorkspaces, ListWebhooks, ListWebhookEvents, ListSubmissions:
	default:
		return nil, &Error{Kind: Invalid}
	}
	ctx, cancel := OperationContext(ctx)
	defer cancel()
	query := make(url.Values, len(req.Query)+1)
	for k, v := range req.Query {
		query[k] = append([]string(nil), v...)
	}
	req.Query = query
	items := make([]json.RawMessage, 0)
	seen := make(map[string]bool)
	initialTotal := -1
	for number := 1; number <= 100; number++ {
		req.Query.Set("page", strconv.Itoa(number))
		var raw json.RawMessage
		if err := c.Do(ctx, req, &raw); err != nil {
			return nil, err
		}
		var p page
		if json.Unmarshal(raw, &p) != nil {
			return nil, &Error{Kind: Malformed}
		}
		if number == 1 && first != nil {
			*first = raw
		}
		var batch []json.RawMessage
		var total *int
		switch req.Operation {
		case ListForms, ListWorkspaces:
			batch, total = p.Items, p.Total
		case ListWebhooks:
			batch, total = p.Webhooks, p.TotalCount
		case ListWebhookEvents:
			batch, total = p.Events, p.TotalNumberOfEvents
		case ListSubmissions:
			batch = p.Submissions
			if p.SubmissionTotals != nil {
				switch req.Query.Get("filter") {
				case "", "all":
					total = p.SubmissionTotals.All
				case "completed":
					total = p.SubmissionTotals.Completed
				case "partial":
					total = p.SubmissionTotals.Partial
				}
			}
		}
		if p.Page == nil || *p.Page != number || p.Limit == nil || *p.Limit <= 0 || p.HasMore == nil || total == nil || *total < 0 || batch == nil || len(batch) > *p.Limit {
			return nil, &Error{Kind: Malformed}
		}
		if initialTotal < 0 {
			initialTotal = *total
		}
		if initialTotal != *total {
			return nil, &Error{Kind: Malformed}
		}
		for _, item := range batch {
			var identity struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(item, &identity) != nil || identity.ID == "" || seen[identity.ID] {
				return nil, &Error{Kind: Malformed}
			}
			seen[identity.ID] = true
		}
		items = append(items, batch...)
		if len(items) > initialTotal || (*p.HasMore && (len(batch) == 0 || len(items) >= initialTotal)) {
			return nil, &Error{Kind: Malformed}
		}
		if !*p.HasMore {
			// The total counts submissions that the afterId cursor skips.
			if req.Query.Get("afterId") == "" && len(items) != initialTotal {
				return nil, &Error{Kind: Malformed}
			}
			return items, nil
		}
	}
	return nil, &Error{Kind: Malformed}
}
