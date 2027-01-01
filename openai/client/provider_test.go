package client

import (
	"context"
	"encoding/json"
	"errors"
	"xallet.app/tab/inference"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGenerateUsesConfiguredCredential(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-secret" {
			t.Errorf("authorization = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["model"] != "test-model" {
			t.Errorf("model = %v", body["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"1","model":"test-model","choices":[{"index":0,"message":{"role":"assistant","content":"works"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer server.Close()
	p, err := NewProvider(server.URL+"/v1", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	req := inference.GenerationRequest{Model: "test-model", Messages: []inference.Message{{Role: inference.RoleUser, Parts: []inference.Part{{Kind: inference.PartKindText, Text: "hello"}}}}}
	resp, err := p.Generate(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Message.Parts) != 1 || resp.Message.Parts[0].Text != "works" {
		t.Fatalf("response = %+v", resp)
	}
}

func TestUnsupportedMediaIsRejected(t *testing.T) {
	p, err := NewProvider("https://example.test/v1", "secret")
	if err != nil {
		t.Fatal(err)
	}
	req := inference.GenerationRequest{Model: "test-model", Messages: []inference.Message{{Role: inference.RoleUser, Parts: []inference.Part{{Kind: inference.PartKindImage, MediaType: "image/png", Data: []byte{1}}}}}}
	_, err = p.Generate(context.Background(), req)
	if !errors.Is(err, inference.ErrUnsupported) {
		t.Fatalf("media silently dropped: %v", err)
	}
}

func TestIncompleteStreamFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"id\":\"1\",\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
	}))
	defer server.Close()
	p, err := NewProvider(server.URL+"/v1", "secret")
	if err != nil {
		t.Fatal(err)
	}
	req := inference.GenerationRequest{Model: "test-model", Messages: []inference.Message{{Role: inference.RoleUser, Parts: []inference.Part{{Kind: inference.PartKindText, Text: "hello"}}}}}
	_, err = p.Stream(context.Background(), req, inference.SinkFunc(func(context.Context, inference.GenerationEvent) error { return nil }))
	if !errors.Is(err, inference.ErrInvalidResponse) {
		t.Fatalf("truncated stream accepted: %v", err)
	}
}

func TestErrorsAreNamedByStatusThenType(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"rate limit", 429, `{"error":{"type":"rate_limit_error"}}`, inference.ErrRateLimit},
		{"quota", 429, `{"error":{"type":"insufficient_quota"}}`, inference.ErrRateLimit},
		{"token limit", 429, `{"error":{"type":"tokens"}}`, inference.ErrRateLimit},
		{"429 without a type", 429, `{"error":{"message":"slow down"}}`, inference.ErrRateLimit},
		{"429 that is not JSON", 429, `slow down`, inference.ErrRateLimit},
		{"429 with a string error", 429, `{"error":"slow down"}`, inference.ErrRateLimit},
		{"bad key", 401, `{"error":{"type":"invalid_request_error","code":"invalid_api_key"}}`, inference.ErrAuthentication},
		{"forbidden", 403, `{"error":{"type":"other"}}`, inference.ErrAuthorization},
		{"bad request", 400, `{"error":{"type":"invalid_request_error"}}`, inference.ErrInvalidRequest},
		{"unknown type", 400, `{"error":{"type":"other"}}`, inference.ErrInvalidRequest},
		{"no such model", 404, `{"error":{"type":"not_found_error"}}`, inference.ErrUnavailable},
		{"server failure", 503, `{"error":{"type":"server_error"}}`, inference.ErrUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer server.Close()
			p, err := NewProvider(server.URL+"/v1", "secret")
			if err != nil {
				t.Fatal(err)
			}
			req := inference.GenerationRequest{Model: "test-model", Messages: []inference.Message{{Role: inference.RoleUser, Parts: []inference.Part{{Kind: inference.PartKindText, Text: "hello"}}}}}
			if _, err := p.Generate(context.Background(), req); !errors.Is(err, c.want) {
				t.Errorf("Generate: %v, want %v", err, c.want)
			}
			sink := inference.SinkFunc(func(context.Context, inference.GenerationEvent) error { return nil })
			if _, err := p.Stream(context.Background(), req, sink); !errors.Is(err, c.want) {
				t.Errorf("Stream: %v, want %v", err, c.want)
			}
			if _, err := p.ListModels(context.Background()); !errors.Is(err, c.want) {
				t.Errorf("ListModels: %v, want %v", err, c.want)
			}
		})
	}
}
