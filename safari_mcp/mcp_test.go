package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAdapterDiscoversAndCallsCallerOwnedSafariMCP(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var methods []string
	var calls []string
	var deletes int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			mu.Lock()
			deletes++
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		methods = append(methods, request.Method)
		if request.Method == "tools/call" {
			calls = append(calls, request.Params.Name)
			if r.Header.Get("Mcp-Name") != request.Params.Name {
				t.Errorf("Mcp-Name header = %q, want %q", r.Header.Get("Mcp-Name"), request.Params.Name)
			}
		}
		mu.Unlock()
		if request.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "relay-session-1")
		} else if r.Header.Get("Mcp-Session-Id") != "relay-session-1" {
			t.Errorf("session header = %q", r.Header.Get("Mcp-Session-Id"))
		}
		if request.Method != "initialize" && r.Header.Get("MCP-Protocol-Version") != defaultProtocolVersion {
			t.Errorf("protocol header = %q", r.Header.Get("MCP-Protocol-Version"))
		}
		if request.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": defaultProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]string{"name": "safaridriver", "version": "27"},
			}
		case "tools/list":
			result = map[string]any{"tools": []any{
				mcpTool("page_info"),
				mcpTool("navigate_to_url", "url"),
				mcpTool("evaluate_javascript", "script"),
				mcpTool("page_interactions", "actions"),
				mcpTool("screenshot"),
			}}
		case "tools/call":
			result = map[string]any{
				"content":           []any{map[string]string{"type": "text", "text": "ok"}},
				"structuredContent": map[string]any{"tool": request.Params.Name},
			}
		default:
			t.Errorf("unexpected method %q", request.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": request.ID, "result": result,
		})
	}))
	defer server.Close()

	handle, err := (adapter{}).Connect(context.Background(), spec{}, target{
		Kind: "browser",
		Endpoints: []endpoint{{
			Name: "safari-mcp", Protocol: "mcp-streamable-http", URL: server.URL,
		}},
	})
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	instance := handle

	requests := map[string]json.RawMessage{
		methodHello:        json.RawMessage(`{}`),
		methodCapabilities: json.RawMessage(`{}`),
		methodDescribe:     json.RawMessage(`{}`),
		methodAct:          json.RawMessage(`{"name":"window.navigate","input":{"url":"https://example.test"}}`),
		methodEvents:       json.RawMessage(`{"limit":10}`),
	}
	for method, params := range requests {
		result, callErr := instance.Call(context.Background(), method, params)
		if callErr != nil || !json.Valid(result) {
			t.Fatalf("Call(%s) = %s, %v", method, result, callErr)
		}
	}
	for _, action := range []string{
		`{"name":"window.evaluate","input":{"expression":"document.title"}}`,
		`{"name":"mcp.tool.screenshot","input":{}}`,
		`{"name":"mcp.call","input":{"name":"page_interactions","arguments":{"actions":[]}}}`,
	} {
		if _, err := instance.Call(context.Background(), methodAct, json.RawMessage(action)); err != nil {
			t.Fatalf("act %s: %v", action, err)
		}
	}
	if health := instance.Health(context.Background()); health.Status != healthHealthy {
		t.Fatalf("health = %#v", health)
	}
	if err := instance.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if deletes != 0 {
		t.Fatalf("adapter sent %d DELETE requests", deletes)
	}
	joinedCalls := strings.Join(calls, ",")
	for _, expected := range []string{"page_info", "navigate_to_url", "evaluate_javascript", "screenshot", "page_interactions"} {
		if !strings.Contains(joinedCalls, expected) {
			t.Errorf("tool calls %q do not contain %q", joinedCalls, expected)
		}
	}
	if !contains(methods, "initialize") || !contains(methods, "tools/list") {
		t.Fatalf("methods = %#v", methods)
	}
}

func TestAdapterRejectsNonHTTPOrMissingTarget(t *testing.T) {
	t.Parallel()
	tests := []target{
		{Kind: "native"},
		{Kind: "browser"},
		{Kind: "browser", Endpoints: []endpoint{{Protocol: "mcp-streamable-http", URL: "stdio:///usr/bin/safaridriver"}}},
	}
	for index, target := range tests {
		if _, err := (adapter{}).Connect(context.Background(), spec{}, target); err == nil {
			t.Fatalf("invalid target %d was accepted", index)
		}
	}
}

func TestDecodeSSE(t *testing.T) {
	t.Parallel()
	value, err := decodeSSE(strings.NewReader("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"ok\":true}}\n\n"))
	if err != nil || !strings.Contains(string(value.Result), `"ok":true`) {
		t.Fatalf("decodeSSE() = %#v, %v", value, err)
	}
}

func mcpTool(name string, required ...string) map[string]any {
	properties := make(map[string]any, len(required))
	for _, value := range required {
		properties[value] = map[string]string{"type": "string"}
	}
	return map[string]any{
		"name": name,
		"inputSchema": map[string]any{
			"type": "object", "properties": properties, "required": required,
		},
	}
}

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func TestEngineServesOneSessionAndRenewsCredentials(t *testing.T) {
	t.Parallel()
	var token atomic.Value
	token.Store("Bearer first")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != token.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		result := map[string]any{}
		if request.Method == "tools/list" {
			result["tools"] = []any{mcpTool("screenshot")}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
	}))
	defer server.Close()
	e := new(engine)
	call := func(operation string, payload any) (any, error) {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return e.call(context.Background(), contractName+"."+operation, raw)
	}
	healthy := func() bool {
		value, err := call("health", nil)
		return err == nil && value.(health).Status == healthHealthy
	}
	if _, err := call("health", nil); err == nil {
		t.Fatal("health answered without a session")
	}
	prepared := func(value string) *connection {
		return &connection{Headers: map[string]string{"Authorization": value}}
	}
	request := connectRequest{Target: target{Kind: "browser", Endpoints: []endpoint{
		{Protocol: "cdp", URL: "http://unused.invalid"},
		{Protocol: mcpProtocol, URL: server.URL, Connection: prepared("Bearer first")},
	}}}
	if _, err := call("connect", request); err != nil {
		t.Fatal(err)
	}
	if _, err := call("connect", request); err == nil {
		t.Fatal("a second session was opened")
	}
	token.Store("Bearer second")
	if healthy() {
		t.Fatal("the retired credential still worked")
	}
	if _, err := call("material", materialUpdate{Endpoint: 0, Connection: *prepared("Bearer second")}); err != nil || healthy() {
		t.Fatalf("another endpoint's material was used: %v", err)
	}
	if _, err := call("material", materialUpdate{Endpoint: 1, Connection: *prepared("Bearer second")}); err != nil || !healthy() {
		t.Fatalf("renewed credential was not used: %v", err)
	}
	stale := prepared("Bearer second")
	stale.ExpiresAt = time.Now().Add(-time.Minute)
	if _, err := call("material", materialUpdate{Endpoint: 1, Connection: *stale}); err == nil || !healthy() {
		t.Fatalf("expired material was accepted or replaced the current one: %v", err)
	}
	if _, err := call("disconnect", nil); err != nil {
		t.Fatal(err)
	}
	value, err := call("events", nil)
	if err != nil || len(value.(eventsResult).Events) != 1 || value.(eventsResult).Cursor != "1" {
		t.Fatalf("events = %#v, %v", value, err)
	}
}

func TestCredentialsNeverFollowARedirectToAnotherOrigin(t *testing.T) {
	t.Parallel()
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer other.Close()
	server := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer server.Close()
	_, err := adapter{}.Connect(context.Background(), spec{}, target{Kind: "browser", Endpoints: []endpoint{{
		Protocol: mcpProtocol, URL: server.URL, Connection: &connection{Headers: map[string]string{"Authorization": "Bearer secret"}},
	}}})
	if err == nil || reached.Load() {
		t.Fatalf("redirect was followed: %v", err)
	}
}

func TestDescriptorDeclaresEveryOperation(t *testing.T) {
	descriptor, err := os.ReadFile("descriptor.json")
	if err != nil {
		t.Fatal(err)
	}
	var value struct {
		Identity  struct{ Version string }
		Contracts []struct {
			Name, Version string
			Operations    []struct{ Name string }
		}
	}
	if err := json.Unmarshal(descriptor, &value); err != nil {
		t.Fatal(err)
	}
	if len(value.Contracts) != 1 || value.Contracts[0].Name != contractName || value.Contracts[0].Version != contractVersion || value.Identity.Version != version {
		t.Fatalf("descriptor = %+v", value)
	}
	var declared []string
	for _, operation := range value.Contracts[0].Operations {
		declared = append(declared, operation.Name)
	}
	if !slices.Equal(declared, operations) {
		t.Fatalf("operations = %v, want %v", declared, operations)
	}
}
