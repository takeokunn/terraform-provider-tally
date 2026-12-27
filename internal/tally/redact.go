package tally

import "encoding/json"

type submissionMetadata struct {
	ID          string  `json:"id"`
	FormID      string  `json:"formId,omitempty"`
	IsCompleted *bool   `json:"isCompleted,omitempty"`
	SubmittedAt string  `json:"submittedAt,omitempty"`
	Locale      *string `json:"locale,omitempty"`
}

type eventMetadata struct {
	ID             string `json:"id"`
	WebhookID      string `json:"webhookId,omitempty"`
	EventType      string `json:"eventType,omitempty"`
	DeliveryStatus string `json:"deliveryStatus,omitempty"`
	StatusCode     *int   `json:"statusCode,omitempty"`
	CreatedAt      string `json:"createdAt,omitempty"`
	UpdatedAt      string `json:"updatedAt,omitempty"`
}

type questionMetadata struct {
	ID    string `json:"id"`
	Type  string `json:"type,omitempty"`
	Title string `json:"title,omitempty"`
}

type webhookMetadata struct {
	ID                 string   `json:"id"`
	FormID             string   `json:"formId,omitempty"`
	URL                string   `json:"url,omitempty"`
	EventTypes         []string `json:"eventTypes,omitempty"`
	ExternalSubscriber *string  `json:"externalSubscriber,omitempty"`
	IsEnabled          *bool    `json:"isEnabled,omitempty"`
	LastSyncedAt       *string  `json:"lastSyncedAt,omitempty"`
	CreatedAt          string   `json:"createdAt,omitempty"`
	UpdatedAt          string   `json:"updatedAt,omitempty"`
	HTTPHeaders        []struct {
		Name string `json:"name"`
	} `json:"httpHeaders,omitempty"`
}

func redactResponse(op Operation, data []byte) ([]byte, error) {
	switch op {
	case GetSubmission:
		var value struct {
			Submission *submissionMetadata `json:"submission"`
			Questions  []questionMetadata  `json:"questions,omitempty"`
		}
		if err := json.Unmarshal(data, &value); err != nil || value.Submission == nil || value.Submission.ID == "" {
			return nil, &Error{Kind: Malformed}
		}
		return json.Marshal(value)
	case ListSubmissions:
		var value struct {
			Page        json.RawMessage      `json:"page"`
			Limit       json.RawMessage      `json:"limit"`
			HasMore     json.RawMessage      `json:"hasMore"`
			Totals      json.RawMessage      `json:"totalNumberOfSubmissionsPerFilter"`
			Submissions []submissionMetadata `json:"submissions"`
			Questions   []questionMetadata   `json:"questions,omitempty"`
		}
		if err := json.Unmarshal(data, &value); err != nil || value.Submissions == nil {
			return nil, &Error{Kind: Malformed}
		}
		for _, item := range value.Submissions {
			if item.ID == "" {
				return nil, &Error{Kind: Malformed}
			}
		}
		return json.Marshal(value)
	case ListWebhookEvents:
		var value struct {
			Page    json.RawMessage `json:"page"`
			Limit   json.RawMessage `json:"limit"`
			HasMore json.RawMessage `json:"hasMore"`
			Total   json.RawMessage `json:"totalNumberOfEvents"`
			Events  []eventMetadata `json:"events"`
		}
		if err := json.Unmarshal(data, &value); err != nil || value.Events == nil {
			return nil, &Error{Kind: Malformed}
		}
		for _, item := range value.Events {
			if item.ID == "" {
				return nil, &Error{Kind: Malformed}
			}
		}
		return json.Marshal(value)
	case ListWebhooks:
		var value struct {
			Page     json.RawMessage   `json:"page"`
			Limit    json.RawMessage   `json:"limit"`
			HasMore  json.RawMessage   `json:"hasMore"`
			Total    json.RawMessage   `json:"totalCount"`
			Webhooks []webhookMetadata `json:"webhooks"`
		}
		if err := json.Unmarshal(data, &value); err != nil || value.Webhooks == nil {
			return nil, &Error{Kind: Malformed}
		}
		for _, item := range value.Webhooks {
			if item.ID == "" {
				return nil, &Error{Kind: Malformed}
			}
		}
		return json.Marshal(value)
	case CreateWebhook:
		var value webhookMetadata
		if err := json.Unmarshal(data, &value); err != nil || value.ID == "" {
			return nil, &Error{Kind: Malformed}
		}
		return json.Marshal(value)
	case GetForm:
		var value map[string]json.RawMessage
		if err := json.Unmarshal(data, &value); err != nil || value == nil {
			return nil, &Error{Kind: Malformed}
		}
		if raw, ok := value["settings"]; ok && string(raw) != "null" {
			var settings map[string]json.RawMessage
			if err := json.Unmarshal(raw, &settings); err != nil || settings == nil {
				return nil, &Error{Kind: Malformed}
			}
			delete(settings, "password")
			var err error
			value["settings"], err = json.Marshal(settings)
			if err != nil {
				return nil, &Error{Kind: Malformed}
			}
		}
		return json.Marshal(value)
	default:
		return data, nil
	}
}
