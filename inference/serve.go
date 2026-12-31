package inference

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/webong/ext/pkg/ext-go/engine/plugin"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/guest/author"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/guest/stream"
	"github.com/webong/ext/pkg/ext-go/engine/plugin/transport/jsonline"
)

const (
	maxStreams = 128             // open, and as many again waiting to be opened
	streamAge  = 5 * time.Minute // the longest a stream lives or waits
	audioChunk = 64 << 10
)

// Serve runs the provider as an ext.intelligence.inference/v1 guest over stdio until
// the host closes it. The guest's revision is the digest of its executable.
func Serve(ctx context.Context, id, version string, provider Provider) error {
	revision, err := executableDigest()
	if err != nil {
		return err
	}
	registry, err := register(plugin.Identity{ID: id, Revision: revision, Version: version}, provider)
	if err != nil {
		return err
	}
	guest, err := registry.Guest(author.Options{Authorize: authorize})
	if err != nil {
		return err
	}
	return jsonline.ServeStdio(ctx, guest)
}

// authorize admits the host that started this process: it holds the pipe, and
// it decides which of its own callers may use the adapter.
func authorize(ctx context.Context, _ plugin.Request) error { return ctx.Err() }

func executableDigest() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// register declares the whole contract and routes it to the provider.
func register(identity plugin.Identity, provider Provider) (*author.Registry, error) {
	registry, err := author.New(identity)
	if err != nil {
		return nil, err
	}
	waiting := &pending{streams: map[StreamOpen]producer{}}
	streams, err := stream.New(stream.Options{
		Capacity: maxStreams, MaxAge: streamAge, Open: waiting.open,
		Scope: func(context.Context, plugin.Request) (string, error) { return ContractName, nil },
	})
	if err != nil {
		return nil, err
	}
	return registry, errors.Join(
		observation(registry, OperationCapabilities, func(ctx context.Context, _ Empty) (ProviderInfo, error) {
			return provider.Info(ctx)
		}),
		observation(registry, OperationHealth, func(ctx context.Context, _ Empty) (Health, error) {
			_, err := provider.Info(ctx)
			return Health{Status: "healthy", Ready: true}, err
		}),
		action(registry, OperationGenerate, func(ctx context.Context, request GenerationRequest) (GenerationResponse, error) {
			if generator, ok := provider.(Generator); ok {
				return generator.Generate(ctx, request)
			}
			return GenerationResponse{}, ErrUnsupported
		}),
		streaming(registry, OperationStream, func(_ context.Context, request GenerationRequest) (StreamHandle, error) {
			if streamer, ok := provider.(Streamer); ok {
				return waiting.add(OperationStream, generation(streamer, request))
			}
			return StreamHandle{}, ErrUnsupported
		}),
		action(registry, OperationEmbed, func(ctx context.Context, request EmbeddingRequest) (EmbeddingResponse, error) {
			if embedder, ok := provider.(Embedder); ok {
				return embedder.Embed(ctx, request)
			}
			return EmbeddingResponse{}, ErrUnsupported
		}),
		action(registry, OperationTranscribe, func(ctx context.Context, request TranscriptionRequest) (TranscriptionResponse, error) {
			if transcriber, ok := provider.(Transcriber); ok {
				return transcriber.Transcribe(ctx, request)
			}
			return TranscriptionResponse{}, ErrUnsupported
		}),
		streaming(registry, OperationSynthesize, func(_ context.Context, request SpeechRequest) (StreamHandle, error) {
			if synthesizer, ok := provider.(Synthesizer); ok {
				return waiting.add(OperationSynthesize, speech(synthesizer, request))
			}
			return StreamHandle{}, ErrUnsupported
		}),
		observation(registry, OperationModels, func(ctx context.Context, _ Empty) (ModelList, error) {
			lister, ok := provider.(ModelLister)
			if !ok {
				return ModelList{}, ErrUnsupported
			}
			models, err := lister.ListModels(ctx)
			return ModelList{Models: append([]ModelInfo{}, models...)}, err
		}),
		action(registry, OperationClose, func(context.Context, Empty) (Empty, error) {
			return Empty{}, errors.Join(streams.Close(), provider.Close())
		}),
		streams.Register(registry),
	)
}

func observation[I, O any](registry *author.Registry, name string, handle func(context.Context, I) (O, error)) error {
	return operation(registry, plugin.Operation{Name: name, Surface: "observation"}, handle)
}

func action[I, O any](registry *author.Registry, name string, handle func(context.Context, I) (O, error)) error {
	return operation(registry, plugin.Operation{Name: name, Surface: "action"}, handle)
}

func streaming[I any](registry *author.Registry, name string, handle func(context.Context, I) (StreamHandle, error)) error {
	return operation(registry, plugin.Operation{Name: name, Surface: "action", Progress: true}, handle)
}

func operation[I, O any](registry *author.Registry, declared plugin.Operation, handle func(context.Context, I) (O, error)) error {
	method := author.Method[RequestEnvelope[I], ResponseEnvelope[O]]{
		Contract: plugin.ContractRef{Name: ContractName, Version: ContractVersion}, Operation: declared,
		ValidateInput: func(request RequestEnvelope[I]) error {
			_, err := request.Open(declared.Name)
			return err
		},
	}
	return author.Register(registry, method, func(ctx context.Context, _ plugin.Request, request RequestEnvelope[I]) (ResponseEnvelope[O], error) {
		output, err := handle(ctx, *request.Data)
		return NewResponse(declared.Name, output), wireError(err)
	})
}

// producer runs one stream and hands every item to emit, which blocks while the
// host is behind and fails once the stream is closed.
type producer func(ctx context.Context, emit func(item any) error) error

func generation(streamer Streamer, request GenerationRequest) producer {
	return func(ctx context.Context, emit func(any) error) error {
		// The host sees only events, so the response has to be one: a provider that
		// does not emit its own completed event gets one with what Stream returned.
		completed := false
		response, err := streamer.Stream(ctx, request, SinkFunc(func(_ context.Context, event GenerationEvent) error {
			completed = completed || event.Kind == EventKindCompleted
			return emit(event)
		}))
		if err != nil || completed {
			return err
		}
		return emit(GenerationEvent{Kind: EventKindCompleted, Response: response})
	}
}

func speech(synthesizer Synthesizer, request SpeechRequest) producer {
	return func(ctx context.Context, emit func(any) error) error {
		audio, err := synthesizer.Synthesize(ctx, request)
		if err != nil {
			return err
		}
		defer audio.Close()
		defer context.AfterFunc(ctx, func() { _ = audio.Close() })()
		buffer := make([]byte, audioChunk)
		for {
			n, err := audio.Read(buffer)
			if n > 0 {
				if err := emit(buffer[:n]); err != nil {
					return err
				}
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
}

// pending holds the streams an operation returned a handle for, until the host
// opens them. An unopened stream has not called the provider yet.
type pending struct {
	mu      sync.Mutex
	streams map[StreamOpen]producer
}

func (p *pending) add(operation string, produce producer) (StreamHandle, error) {
	key := StreamOpen{Op: operation, ID: rand.Text()}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.streams) >= maxStreams {
		return StreamHandle{}, ErrResourceExhausted
	}
	p.streams[key] = produce
	time.AfterFunc(streamAge, func() { p.take(key) })
	return StreamHandle{ID: key.ID}, nil
}

func (p *pending) take(key StreamOpen) producer {
	p.mu.Lock()
	defer p.mu.Unlock()
	produce := p.streams[key]
	delete(p.streams, key)
	return produce
}

// open starts the stream. ctx ends when the stream is closed or too old.
func (p *pending) open(ctx context.Context, _ plugin.Request, parameters json.RawMessage) (stream.Reader, error) {
	var key StreamOpen
	if err := json.Unmarshal(parameters, &key); err != nil {
		return nil, &plugin.RemoteError{Code: "invalid_input", Message: "stream parameters must be a StreamOpen"}
	}
	produce := p.take(key)
	if produce == nil {
		return nil, &plugin.RemoteError{Code: "not_found", Message: "stream not found"}
	}
	ctx, cancel := context.WithCancel(ctx)
	r := &reader{items: make(chan json.RawMessage, 64), cancel: cancel}
	go func() {
		defer close(r.items)
		r.err = produce(ctx, func(item any) error {
			data, err := json.Marshal(item)
			if err != nil {
				return err
			}
			select {
			case r.items <- data:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	return r, nil
}

// reader is the host's end of a stream.
type reader struct {
	items  chan json.RawMessage
	err    error // set before items is closed
	cancel context.CancelFunc
}

// Read waits for one item and returns it with those already there. A failure is
// returned alone, after the items before it.
func (r *reader) Read(ctx context.Context, limit int) ([]json.RawMessage, bool, error) {
	var batch []json.RawMessage
	select {
	case item, open := <-r.items:
		if !open {
			return nil, true, wireError(r.err)
		}
		batch = append(batch, item)
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
	for len(batch) < limit {
		select {
		case item, open := <-r.items:
			if !open {
				return batch, r.err == nil, nil
			}
			batch = append(batch, item)
		default:
			return batch, false, nil
		}
	}
	return batch, false, nil
}

func (r *reader) Close() error {
	r.cancel()
	return nil
}
