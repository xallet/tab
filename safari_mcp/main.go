// Command safari_mcp is an ext package that attaches Cymonkey to a
// caller-owned Safari MCP server. It serves display.engine/v1, one session per
// process.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	packagekit "github.com/webong/ext/pkg/ext-go/engine/plugin/package"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/transport/jsonline"
)

const version = "0.1.0"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "safari-mcp:", err)
		os.Exit(1)
	}
}

func run() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	descriptor, err := packagekit.LoadDescriptor(filepath.Join(filepath.Dir(executable), "ext.json"))
	if err != nil {
		return err
	}
	return jsonline.ServeFunc(context.Background(), descriptor, new(engine).call, jsonline.FuncOptions{})
}

// engine serves the display.engine operations.
type engine struct {
	mu      sync.Mutex
	session *instance
	events  []lifecycleEvent
}

func (e *engine) call(ctx context.Context, method string, payload json.RawMessage) (any, error) {
	switch method {
	case contractName + ".inspect":
		return adapter{}.Inspect(), nil
	case contractName + ".connect":
		request, err := decode[connectRequest](payload)
		if err != nil {
			return nil, err
		}
		return e.connect(ctx, request)
	case contractName + ".events":
		return e.readEvents(payload)
	}
	e.mu.Lock()
	session := e.session
	e.mu.Unlock()
	if session == nil {
		return nil, errors.New("no display session is connected")
	}
	switch method {
	case contractName + ".call":
		request, err := decode[callRequest](payload)
		if err != nil {
			return nil, err
		}
		return session.Call(ctx, request.Method, request.Params)
	case contractName + ".authorize":
		request, err := decode[authorizeRequest](payload)
		if err != nil {
			return nil, err
		}
		return session.Authorize(ctx, request)
	case contractName + ".health":
		return session.Health(ctx), nil
	case contractName + ".material":
		request, err := decode[materialUpdate](payload)
		if err != nil {
			return nil, err
		}
		if request.Endpoint != session.endpointIndex {
			return struct{}{}, nil // another endpoint of the target, which this adapter does not use
		}
		return struct{}{}, session.material.update(request.Connection)
	case contractName + ".disconnect":
		return struct{}{}, e.disconnect(ctx)
	}
	return nil, fmt.Errorf("unsupported method %q", method)
}

func decode[T any](payload json.RawMessage) (T, error) {
	var value T
	if len(payload) == 0 || string(payload) == "null" {
		return value, errors.New("method parameters are required")
	}
	if err := json.Unmarshal(payload, &value); err != nil {
		return value, errors.New("decode method parameters")
	}
	return value, nil
}

func (e *engine) connect(ctx context.Context, request connectRequest) (any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session != nil {
		return nil, errors.New("a display session is already connected")
	}
	session, err := adapter{}.Connect(ctx, request.Spec, request.Target)
	if err != nil {
		return nil, err
	}
	e.session = session
	return connectResult{Capabilities: session.Capabilities()}, nil
}

func (e *engine) disconnect(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	session := e.session
	if session == nil {
		return nil
	}
	e.session = nil
	err := session.Disconnect(ctx)
	for event := range session.Lifecycle() {
		e.events = append(e.events, event)
	}
	return err
}

func (e *engine) readEvents(payload json.RawMessage) (any, error) {
	var request struct {
		Cursor string `json:"cursor"`
	}
	if len(payload) != 0 && json.Unmarshal(payload, &request) != nil {
		return nil, errors.New("decode events request")
	}
	cursor := 0
	if request.Cursor != "" {
		parsed, err := strconv.Atoi(request.Cursor)
		if err != nil || parsed < 0 {
			return nil, errors.New("events cursor is not valid")
		}
		cursor = parsed
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	cursor = min(cursor, len(e.events))
	return eventsResult{Cursor: strconv.Itoa(len(e.events)), Events: append([]lifecycleEvent{}, e.events[cursor:]...)}, nil
}
