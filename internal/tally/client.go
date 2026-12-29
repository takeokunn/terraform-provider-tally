package tally

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type ErrorKind string

const (
	Invalid     ErrorKind = "invalid"
	Forbidden   ErrorKind = "permission"
	NotFound    ErrorKind = "not_found"
	RateLimited ErrorKind = "rate_limited"
	Server      ErrorKind = "server"
	Transport   ErrorKind = "transport"
	Malformed   ErrorKind = "malformed"
	HTTP        ErrorKind = "http"
)

type Error struct {
	Kind   ErrorKind
	Status int
}

func (e *Error) Error() string { return fmt.Sprintf("tally: %s (HTTP %d)", e.Kind, e.Status) }

type Client struct {
	key  string
	http *http.Client
}

func New(key string) (*Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	transport.ForceAttemptHTTP2 = false
	transport.TLSClientConfig = nil
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	return NewWithTransport(key, transport)
}

func NewWithTransport(key string, transport http.RoundTripper) (*Client, error) {
	if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "\r\n") || transport == nil {
		return nil, &Error{Kind: Invalid}
	}
	return &Client{key: key, http: &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var placeholder = regexp.MustCompile(`\{([A-Za-z]+)\}`)

type Request struct {
	Operation      Operation
	IDs            map[string]string
	Query          url.Values
	Body           any
	ExpectedStatus int
}

func (c *Client) Do(ctx context.Context, input Request, output any) error {
	ctx, operationCancel := OperationContext(ctx)
	defer operationCancel()
	op, ok := operations[input.Operation]
	if !ok || op.excluded {
		return &Error{Kind: Invalid}
	}
	if !validQuery(input.Operation, input.Query) {
		return &Error{Kind: Invalid}
	}
	path := op.path
	fields := placeholder.FindAllStringSubmatch(path, -1)
	if len(fields) != len(input.IDs) {
		return &Error{Kind: Invalid}
	}
	for _, field := range fields {
		id, ok := input.IDs[field[1]]
		if !ok || !identifier.MatchString(id) {
			return &Error{Kind: Invalid}
		}
		path = strings.Replace(path, field[0], id, 1)
	}
	var body io.Reader
	var encoded []byte
	if input.Body != nil {
		b, err := json.Marshal(input.Body)
		if err != nil {
			return &Error{Kind: Invalid}
		}
		encoded = b
	}
	if !validBody(input.Operation, encoded) {
		return &Error{Kind: Invalid}
	}
	if ctx.Err() != nil {
		return &Error{Kind: Transport}
	}
	if encoded != nil {
		body = bytes.NewReader(encoded)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	u := url.URL{Scheme: "https", Host: "api.tally.so", Path: path, RawQuery: input.Query.Encode()}
	req, err := http.NewRequestWithContext(ctx, op.method, u.String(), body)
	if err != nil {
		return &Error{Kind: Invalid}
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &Error{Kind: Transport}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		kind := HTTP
		switch {
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			kind = Forbidden
		case resp.StatusCode == 404:
			kind = NotFound
		case resp.StatusCode == 429:
			kind = RateLimited
		case resp.StatusCode >= 500:
			kind = Server
		}
		return &Error{Kind: kind, Status: resp.StatusCode}
	}
	if input.Operation == DeleteForm && resp.StatusCode != http.StatusNoContent {
		return &Error{Kind: Malformed, Status: resp.StatusCode}
	}
	if input.ExpectedStatus != 0 && resp.StatusCode != input.ExpectedStatus {
		return &Error{Kind: Malformed, Status: resp.StatusCode}
	}
	if input.Operation == UpdateBlocks && output == nil {
		return nil
	}
	if output == nil && resp.StatusCode == http.StatusNoContent {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (32<<20)+1))
	if err != nil || len(data) > 32<<20 || !json.Valid(data) || (input.Operation != GetDropOff && bytes.Equal(bytes.TrimSpace(data), []byte("null"))) {
		return &Error{Kind: Malformed, Status: resp.StatusCode}
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) && output != nil {
		switch output.(type) {
		case *json.RawMessage, *any:
		default:
			return &Error{Kind: Malformed, Status: resp.StatusCode}
		}
	}
	data, err = redactResponse(input.Operation, data)
	if err != nil {
		return &Error{Kind: Malformed, Status: resp.StatusCode}
	}
	if output != nil && json.Unmarshal(data, output) != nil {
		return &Error{Kind: Malformed, Status: resp.StatusCode}
	}
	return nil
}

func OperationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 120*time.Second)
}
