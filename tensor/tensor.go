// Package tensor is the code the model runtimes of this repository share: the types
// generated from ext.intelligence.tensor/v1, the rules its schema cannot say, and a
// guest that checks a model and keeps the last one loaded.
package tensor

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// MaxBytes bounds the tensor data of one request and of one response.
const MaxBytes = 16 << 20

// maxTensors bounds the tensors of one request and of one response.
const maxTensors = 64

var (
	// ErrInvalid reports a request the contract or the model does not allow.
	ErrInvalid = errors.New("invalid tensor inference request")
	// ErrDevice reports a device that this machine or runtime does not have.
	ErrDevice = errors.New("the device can't be used")
)

// FromFloat32 copies values into a tensor.
func FromFloat32(shape []int, values []float32) Tensor {
	data := make([]byte, 0, 4*len(values))
	for _, value := range values {
		data = binary.LittleEndian.AppendUint32(data, math.Float32bits(value))
	}
	return Tensor{Shape: shape, Data: data, Format: "float32"}
}

// Validate checks the tensor's format and shape, and that data fills the shape.
func (t Tensor) Validate() error {
	if t.Format != "float32" {
		return fmt.Errorf("%w: tensor format %q is not supported", ErrInvalid, t.Format)
	}
	size, err := ByteSize(t.Shape)
	if err != nil {
		return err
	}
	if len(t.Data) != size {
		return fmt.Errorf("%w: tensor holds %d bytes, its shape needs %d", ErrInvalid, len(t.Data), size)
	}
	return nil
}

// ByteSize is the size of a float32 tensor, which is at most MaxBytes.
func ByteSize(shape []int) (int, error) {
	if len(shape) < 1 || len(shape) > 8 {
		return 0, fmt.Errorf("%w: a tensor has 1 to 8 dimensions", ErrInvalid)
	}
	size := 4
	for _, dimension := range shape {
		if dimension < 1 || dimension > MaxBytes/size {
			return 0, fmt.Errorf("%w: tensor shape %v is out of range", ErrInvalid, shape)
		}
		size *= dimension
	}
	return size, nil
}

func validateAll(tensors []Tensor) error {
	if len(tensors) < 1 || len(tensors) > maxTensors {
		return fmt.Errorf("%w: expected 1 to %d tensors", ErrInvalid, maxTensors)
	}
	total := 0
	for _, tensor := range tensors {
		if err := tensor.Validate(); err != nil {
			return err
		}
		if total += len(tensor.Data); total > MaxBytes {
			return fmt.Errorf("%w: tensors exceed %d bytes", ErrInvalid, MaxBytes)
		}
	}
	return nil
}

// Validate checks the request.
func (r InferRequest) Validate() error {
	if !filepath.IsAbs(r.Root) {
		return fmt.Errorf("%w: an absolute model root is required", ErrInvalid)
	}
	if _, err := parseReference(r.Reference); err != nil {
		return err
	}
	if !slices.Contains([]string{"", "cpu", "gpu", "npu", "neuralEngine"}, r.Device) {
		return fmt.Errorf("%w: unknown device %q", ErrInvalid, r.Device)
	}
	return validateAll(r.Inputs)
}

// Validate checks the response.
func (r InferResponse) Validate() error { return validateAll(r.Outputs) }

type reference struct{ provider, name, version string }

var part = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func parseReference(value string) (reference, error) {
	provider, rest, _ := strings.Cut(value, "/")
	name, version, _ := strings.Cut(rest, "@")
	if !part.MatchString(provider) || !part.MatchString(name) || !part.MatchString(version) {
		return reference{}, fmt.Errorf("%w: a model reference is provider/name@version", ErrInvalid)
	}
	return reference{provider, name, version}, nil
}
