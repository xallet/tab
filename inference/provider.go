// Package inference is what the AI adapters share: the types of ext's
// ext.intelligence.inference/v1, the interfaces an adapter implements, and Serve, which
// runs an adapter as an ext plugin guest.
//
// contract_gen.go is generated from ext's contract and rules.go checks what its
// schema cannot say; testdata holds both to ext's own cases. Nothing here knows
// a particular provider.
package inference

import (
	"context"
	"io"
	"strings"
)

// Provider is what every adapter implements. It also implements the interfaces
// below for the operations it supports; the others fail with ErrUnsupported.
type Provider interface {
	// Info describes the provider. It never holds a credential.
	Info(context.Context) (ProviderInfo, error)
	Close() error
}

// Generator performs one generation.
type Generator interface {
	Generate(context.Context, GenerationRequest) (GenerationResponse, error)
}

// Streamer performs one generation and sends its events to the sink.
type Streamer interface {
	Stream(context.Context, GenerationRequest, EventSink) (GenerationResponse, error)
}

// Embedder embeds inputs.
type Embedder interface {
	Embed(context.Context, EmbeddingRequest) (EmbeddingResponse, error)
}

// Transcriber transcribes audio.
type Transcriber interface {
	Transcribe(context.Context, TranscriptionRequest) (TranscriptionResponse, error)
}

// Synthesizer turns text into audio.
type Synthesizer interface {
	Synthesize(context.Context, SpeechRequest) (SpeechStream, error)
}

// ModelLister lists the models the provider can serve.
type ModelLister interface {
	ListModels(context.Context) ([]ModelInfo, error)
}

// SpeechStream is synthesized audio. Closing it ends a Read in progress.
type SpeechStream interface{ io.ReadCloser }

// EventSink receives streaming events. An error from Emit ends the stream.
type EventSink interface {
	Emit(ctx context.Context, event GenerationEvent) error
}

// SinkFunc adapts a function to EventSink.
type SinkFunc func(context.Context, GenerationEvent) error

func (f SinkFunc) Emit(ctx context.Context, event GenerationEvent) error { return f(ctx, event) }

// Present reports whether the part has a reference.
func (r MediaReference) Present() bool { return r != MediaReference{} }

// Text returns the response's text parts, joined.
func (r GenerationResponse) Text() string {
	var text strings.Builder
	for _, part := range r.Message.Parts {
		if part.Kind == PartKindText {
			text.WriteString(part.Text)
		}
	}
	return text.String()
}
