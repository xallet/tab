package inference

import (
	"context"
	"errors"
	"strings"

	"github.com/webong/ext/pkg/ext-go/engine/plugin"
)

// The categories an operation fails with, one for each code of the contract.
var (
	ErrAuthentication    = errors.New("authentication required")
	ErrAuthorization     = errors.New("authorization failed")
	ErrRateLimit         = errors.New("rate limited")
	ErrTimeout           = errors.New("operation timed out")
	ErrCanceled          = errors.New("operation canceled")
	ErrUnavailable       = errors.New("provider unavailable")
	ErrUnsupported       = errors.New("operation or modality not supported")
	ErrInvalidRequest    = errors.New("invalid request")
	ErrInvalidResponse   = errors.New("invalid provider response")
	ErrResourceExhausted = errors.New("resource exhausted")
	ErrIncompatibleModel = errors.New("incompatible model")
	ErrTransientNative   = errors.New("transient native failure")
)

var codes = []struct {
	category error
	code     string
}{
	{ErrAuthentication, CodeAuthentication}, {ErrAuthorization, CodeAuthorization},
	{ErrRateLimit, CodeRateLimit}, {ErrTimeout, CodeTimeout}, {ErrCanceled, CodeCanceled},
	{ErrUnavailable, CodeUnavailable}, {ErrUnsupported, CodeUnsupported},
	{ErrInvalidRequest, CodeInvalidRequest}, {ErrInvalidResponse, CodeInvalidResponse},
	{ErrResourceExhausted, CodeResourceExhausted}, {ErrIncompatibleModel, CodeIncompatibleModel},
	{ErrTransientNative, CodeTransientNative},
	{context.Canceled, CodeCanceled}, {context.DeadlineExceeded, CodeTimeout},
}

// Failure is a provider failure whose message the host may see. The message
// never holds a credential or a provider's response body.
type Failure struct {
	Category error
	Message  string
	Provider string
}

func (f *Failure) Error() string { return f.Provider + ": " + f.Message }
func (f *Failure) Unwrap() error { return f.Category }

// NewRemoteError is the failure of a provider in one of the Err categories.
func NewRemoteError(category error, message, provider string) *Failure {
	return &Failure{Category: category, Message: message, Provider: provider}
}

// wireError is what the host receives. Only a Failure's message is sent: any
// other error could quote a request or a response.
func wireError(err error) error {
	if err == nil {
		return nil
	}
	wire := &plugin.RemoteError{Code: CodeUnavailable, Message: "provider operation failed"}
	for _, known := range codes {
		if errors.Is(err, known.category) {
			wire.Code, wire.Message = known.code, known.category.Error()
			break
		}
	}
	var failure *Failure
	if errors.As(err, &failure) && failure.Message != "" {
		wire.Message = strings.ToValidUTF8(failure.Message[:min(len(failure.Message), 1024)], "")
	}
	return wire
}
