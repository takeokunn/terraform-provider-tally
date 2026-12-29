package tally

import (
	"bytes"
	"encoding/json"
)

type submissionMetadata struct {
	ID          string `json:"id"`
	FormID      string `json:"formId,omitempty"`
	IsCompleted *bool  `json:"isCompleted,omitempty"`
	SubmittedAt string `json:"submittedAt,omitempty"`
}

type submissionTotalsMetadata struct {
	All       *int `json:"all,omitempty"`
	Completed *int `json:"completed,omitempty"`
	Partial   *int `json:"partial,omitempty"`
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
	} `json:"httpHeaders"`
	SigningSecret     json.RawMessage `json:"signingSecret,omitempty"`
	headersPresent    bool
	subscriberPresent bool
}

func (w *webhookMetadata) UnmarshalJSON(data []byte) error {
	type metadata webhookMetadata
	var value metadata
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*w = webhookMetadata(value)
	if string(w.SigningSecret) != `"********"` && string(w.SigningSecret) != "null" {
		w.SigningSecret = nil
	}
	_, w.headersPresent = fields["httpHeaders"]
	_, w.subscriberPresent = fields["externalSubscriber"]
	return nil
}

func (w webhookMetadata) MarshalJSON() ([]byte, error) {
	type metadata webhookMetadata
	data, err := json.Marshal(metadata(w))
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	// A missing key and an explicit null mean different things to callers.
	if !w.headersPresent {
		delete(fields, "httpHeaders")
	}
	if w.subscriberPresent && w.ExternalSubscriber == nil {
		fields["externalSubscriber"] = json.RawMessage("null")
	}
	return json.Marshal(fields)
}

func redactResponse(op Operation, data []byte) ([]byte, error) {
	switch op {
	case GetSubmission:
		var value struct {
			Submission *submissionMetadata `json:"submission"`
		}
		if err := json.Unmarshal(data, &value); err != nil || value.Submission == nil || value.Submission.ID == "" {
			return nil, &Error{Kind: Malformed}
		}
		return json.Marshal(value)
	case ListSubmissions:
		var value struct {
			Page        json.RawMessage           `json:"page"`
			Limit       json.RawMessage           `json:"limit"`
			HasMore     json.RawMessage           `json:"hasMore"`
			Totals      *submissionTotalsMetadata `json:"totalNumberOfSubmissionsPerFilter"`
			Submissions []submissionMetadata      `json:"submissions"`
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
			// The key stays, masked, so that callers can tell a set password from an absent key.
			if value, ok := settings["password"]; ok && !bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				settings["password"] = json.RawMessage(`"********"`)
			}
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
