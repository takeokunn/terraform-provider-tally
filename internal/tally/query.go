package tally

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

func validQuery(op Operation, q url.Values) bool {
	allowed := map[string]bool{}
	switch op {
	case ListForms:
		allowed = map[string]bool{"page": true, "limit": true, "workspaceIds": true}
	case GetMe:
		allowed = map[string]bool{"timezone": true}
	case ListWorkspaces, ListWebhookEvents:
		allowed = map[string]bool{"page": true}
	case ListWebhooks:
		allowed = map[string]bool{"page": true, "limit": true, "formId": true}
	case ListSubmissions:
		allowed = map[string]bool{"page": true, "limit": true, "filter": true, "startDate": true, "endDate": true, "afterId": true}
	case GetMetrics, GetVisits, GetSubmissionAnalytics, GetDimensions, GetDropOff:
		allowed = map[string]bool{"period": true}
		if len(q["period"]) != 1 {
			return false
		}
	}
	for name, values := range q {
		if !allowed[name] || len(values) == 0 || (name != "workspaceIds" && len(values) != 1) {
			return false
		}
		for _, value := range values {
			if value == "" || strings.ContainsAny(value, "\r\n") {
				return false
			}
			switch name {
			case "page", "limit":
				n, err := strconv.Atoi(value)
				if err != nil || n < 1 || (name == "limit" && n > 500) || (name == "limit" && op == ListWebhooks && n > 100) {
					return false
				}
			case "workspaceIds", "formId", "afterId":
				if !identifier.MatchString(value) {
					return false
				}
			case "startDate", "endDate":
				if _, err := time.Parse(time.RFC3339, value); err != nil {
					return false
				}
			case "filter":
				if value != "all" && value != "completed" && value != "partial" {
					return false
				}
			case "period":
				switch value {
				case "today", "yesterday", "24h", "7d", "30d", "3m", "6m", "12m", "all":
				default:
					return false
				}
			}
		}
	}
	return true
}
