package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/webong/ext/pkg/ext-go/engine/plugin"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/guest/author"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/guest/stream"
)

// host calls a guest in process.
type host struct{ guest *plugin.Guest }

func (h host) Call(ctx context.Context, contract plugin.ContractRef, operation string, payload json.RawMessage) (json.RawMessage, error) {
	descriptor, err := h.guest.Handshake(ctx)
	if err != nil {
		return nil, err
	}
	declared, err := descriptor.Lookup(contract, operation)
	if err != nil {
		return nil, err
	}
	response, err := h.guest.Invoke(ctx, plugin.Request{
		APIVersion: plugin.APIVersion, ID: "1", Plugin: descriptor.Identity, Surface: declared.Surface, Contract: contract, Operation: operation,
		Payload: payload, Deadline: time.Now().Add(10 * time.Second),
	})
	if err != nil {
		return nil, err
	}
	if response.Error != nil {
		return nil, response.Error
	}
	return response.Payload, nil
}

func open(t *testing.T, provider Provider) host {
	t.Helper()
	registry, err := register(plugin.Identity{ID: "fake", Revision: "r1", Version: "1.0.0"}, provider)
	if err != nil {
		t.Fatal(err)
	}
	guest, err := registry.Guest(author.Options{Authorize: authorize})
	if err != nil {
		t.Fatal(err)
	}
	return host{guest}
}

func call[O any](h host, operation string, input any) (O, error) {
	response, err := author.Call(context.Background(), h, author.Method[RequestEnvelope[any], ResponseEnvelope[O]]{
		Contract: plugin.ContractRef{Name: ContractName, Version: ContractVersion}, Operation: plugin.Operation{Name: operation},
	}, NewRequest(operation, "call-1", input))
	if err != nil {
		var none O
		return none, err
	}
	return response.Open(operation)
}

func openStream(t *testing.T, h host, operation string, input any) *stream.Client {
	t.Helper()
	handle, err := call[StreamHandle](h, operation, input)
	if err != nil {
		t.Fatal(err)
	}
	parameters, _ := json.Marshal(StreamOpen{Op: operation, ID: handle.ID})
	client, err := stream.Open(t.Context(), h, parameters)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func readAll(ctx context.Context, client *stream.Client) (items []json.RawMessage, err error) {
	for {
		batch, err := client.Read(ctx, 16)
		if err != nil {
			return items, err
		}
		items = append(items, batch.Items...)
		if batch.Done {
			return items, nil
		}
	}
}

// bare supports no optional operation.
type bare struct{ info error }

func (b bare) Info(context.Context) (ProviderInfo, error) { return ProviderInfo{ID: "fake"}, b.info }
func (bare) Close() error                                 { return nil }

type full struct {
	bare
	events []GenerationEvent
	err    error
	audio  io.ReadCloser
}

func (f full) response(model string) GenerationResponse {
	return GenerationResponse{Model: model, StopReason: FinishReasonStop, Message: Message{Role: RoleAssistant, Parts: []Part{{Kind: PartKindText, Text: "hi"}}}}
}
func (f full) Generate(_ context.Context, r GenerationRequest) (GenerationResponse, error) {
	return f.response(r.Model), f.err
}
func (f full) Stream(ctx context.Context, r GenerationRequest, sink EventSink) (GenerationResponse, error) {
	for _, event := range f.events {
		if err := sink.Emit(ctx, event); err != nil {
			return GenerationResponse{}, err
		}
	}
	return f.response(r.Model), f.err
}
func (f full) Synthesize(context.Context, SpeechRequest) (SpeechStream, error) { return f.audio, f.err }
func (f full) ListModels(context.Context) ([]ModelInfo, error)                 { return nil, f.err }

// Every adapter's manifest declares what its guest serves, or no host opens it.
func TestManifestsDeclareWhatIsServed(t *testing.T) {
	registry, err := register(plugin.Identity{ID: "fake", Revision: "r1"}, bare{})
	if err != nil {
		t.Fatal(err)
	}
	contracts := func(v []plugin.Contract) map[string]plugin.Contract {
		byName := map[string]plugin.Contract{}
		for _, contract := range v {
			operations := map[string]plugin.Operation{}
			for _, operation := range contract.Operations {
				operations[operation.Name] = operation
			}
			contract.Operations = nil
			byName[contract.Name+"/"+contract.Version] = contract
			for name, operation := range operations {
				byName[contract.Name+"."+name] = plugin.Contract{Operations: []plugin.Operation{operation}}
			}
		}
		return byName
	}
	want := contracts(registry.Descriptor().Contracts)
	for _, adapter := range []string{"anthropic", "gemini", "ollama", "openai"} {
		var manifest struct{ Contracts []plugin.Contract }
		readJSON(t, filepath.Join("..", adapter, "ext.json"), &manifest)
		if got := contracts(manifest.Contracts); !reflect.DeepEqual(got, want) {
			t.Errorf("%s declares %+v, the guest serves %+v", adapter, got, want)
		}
	}
}

func TestOperationsReachTheProvider(t *testing.T) {
	h := open(t, full{})
	if info, err := call[ProviderInfo](h, OperationCapabilities, Empty{}); err != nil || info.ID != "fake" {
		t.Errorf("capabilities: %+v, %v", info, err)
	}
	if health, err := call[Health](h, OperationHealth, Empty{}); err != nil || !health.Ready {
		t.Errorf("health: %+v, %v", health, err)
	}
	if response, err := call[GenerationResponse](h, OperationGenerate, GenerationRequest{Model: "m"}); err != nil || response.Model != "m" || response.Text() != "hi" {
		t.Errorf("generate: %+v, %v", response, err)
	}
	if models, err := call[json.RawMessage](h, OperationModels, Empty{}); err != nil || string(models) != `{"models":[]}` {
		t.Errorf("no models are %s, %v", models, err)
	}
	if _, err := call[Empty](h, OperationClose, Empty{}); err != nil {
		t.Errorf("close: %v", err)
	}
}

func TestUnsupportedOperations(t *testing.T) {
	h := open(t, bare{})
	for operation, input := range map[string]any{
		OperationGenerate: GenerationRequest{}, OperationStream: GenerationRequest{}, OperationEmbed: EmbeddingRequest{},
		OperationTranscribe: TranscriptionRequest{}, OperationSynthesize: SpeechRequest{}, OperationModels: Empty{},
	} {
		_, err := call[json.RawMessage](h, operation, input)
		wantCode(t, operation, err, CodeUnsupported)
	}
}

func wantCode(t *testing.T, name string, err error, code string) {
	t.Helper()
	var remote *plugin.RemoteError
	if !errors.As(err, &remote) || remote.Code != code {
		t.Errorf("%s: %v, want the code %s", name, err, code)
	}
}

// The engine replaces a code it does not accept, so each has to make the trip.
func TestEveryCodeReachesTheHost(t *testing.T) {
	var contract struct{ Errors []string }
	readJSON(t, "testdata/v1/contract.json", &contract)
	for _, code := range contract.Errors {
		var category error
		for _, known := range codes {
			if known.code == code {
				category = known.category
				break
			}
		}
		if category == nil {
			t.Errorf("no category for %s", code)
			continue
		}
		for _, failure := range []error{fmt.Errorf("wrapped: %w", category), NewRemoteError(category, "seen by the host", "fake")} {
			_, err := call[GenerationResponse](open(t, full{err: failure}), OperationGenerate, GenerationRequest{})
			wantCode(t, code, err, code)
		}
		_, err := readAll(t.Context(), openStream(t, open(t, full{err: category}), OperationStream, GenerationRequest{}))
		wantCode(t, "stream "+code, err, code)
	}
	_, err := call[ProviderInfo](open(t, bare{info: errors.New("key sk-123 refused")}), OperationCapabilities, Empty{})
	wantCode(t, "unknown failure", err, CodeUnavailable)
	if err == nil || bytes.Contains([]byte(err.Error()), []byte("sk-123")) {
		t.Errorf("an unknown failure's text reached the host: %v", err)
	}
}

func TestGenerationStreamEndsWithOneCompletedEvent(t *testing.T) {
	delta := GenerationEvent{Kind: EventKindTextDelta, Text: "hi"}
	completed := GenerationEvent{Kind: EventKindCompleted, Response: full{}.response("own")}
	long := make([]GenerationEvent, 500) // more than the guest buffers
	for i := range long {
		long[i] = delta
	}
	for name, test := range map[string]struct {
		events []GenerationEvent
		model  string
		count  int
	}{
		"from the result":   {[]GenerationEvent{delta}, "m", 2},
		"from the provider": {[]GenerationEvent{delta, completed}, "own", 2},
		"long":              {long, "m", 501},
	} {
		items, err := readAll(t.Context(), openStream(t, open(t, full{events: test.events}), OperationStream, GenerationRequest{Model: "m"}))
		if err != nil || len(items) != test.count {
			t.Fatalf("%s: %d items, %v", name, len(items), err)
		}
		var last GenerationEvent
		if err := json.Unmarshal(items[len(items)-1], &last); err != nil || last.Kind != EventKindCompleted || last.Response.Model != test.model {
			t.Errorf("%s: the last event is %+v, %v", name, last, err)
		}
	}
}

func TestSpeechArrivesWhole(t *testing.T) {
	want := bytes.Repeat([]byte("audio"), 50000)
	items, err := readAll(t.Context(), openStream(t, open(t, full{audio: io.NopCloser(bytes.NewReader(want))}), OperationSynthesize, SpeechRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	for _, item := range items {
		var chunk []byte
		if err := json.Unmarshal(item, &chunk); err != nil {
			t.Fatal(err)
		}
		got = append(got, chunk...)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %d bytes, want %d", len(got), len(want))
	}
}

func TestClosingAStreamStopsTheProvider(t *testing.T) {
	audio, writer := io.Pipe()
	client := openStream(t, open(t, full{audio: audio}), OperationSynthesize, SpeechRequest{})
	if err := client.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() {
		for {
			if _, err := writer.Write([]byte("x")); err != nil {
				stopped <- err
				return
			}
		}
	}()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the audio stream is still open")
	}
}

func TestAStreamOpensOnce(t *testing.T) {
	h := open(t, full{})
	handle, err := call[StreamHandle](h, OperationStream, GenerationRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	wrong, _ := json.Marshal(StreamOpen{Op: OperationSynthesize, ID: handle.ID})
	right, _ := json.Marshal(StreamOpen{Op: OperationStream, ID: handle.ID})
	if _, err := stream.Open(t.Context(), h, wrong); err == nil {
		t.Error("a generation opened as speech")
	}
	if _, err := stream.Open(t.Context(), h, right); err != nil {
		t.Errorf("first open: %v", err)
	}
	if _, err := stream.Open(t.Context(), h, right); err == nil {
		t.Error("a stream opened twice")
	}
}

func TestExecutableDigest(t *testing.T) {
	if digest, err := executableDigest(); err != nil || len(digest) != 64 {
		t.Fatalf("%q, %v, %s", digest, err, os.Args[0])
	}
}
