// Package engine runs .onnx models on a hardware vendor's execution provider of an
// installed ONNX Runtime. The adapter that uses it names the execution provider and
// the devices it has; ONNX Runtime comes from whoever installed it.
package engine

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"

	ort "github.com/yalue/onnxruntime_go"
	"xallet.app/tab/tensor"
)

// Runtime is ONNX Runtime with one vendor's execution provider.
type Runtime struct {
	// Library is the absolute path of ONNX Runtime's shared library, or empty for the
	// one the system's loader finds.
	Library string
	// Options is a JSON object of strings: the execution provider's own options.
	Options string
	// Devices are the contract's devices that Append serves. The first is the default.
	Devices []string
	// Append adds the execution provider to a session. ONNX Runtime still runs on the
	// CPU the parts of a model that the execution provider can't.
	Append func(session *ort.SessionOptions, options map[string]string) error
}

func (r *Runtime) open() error {
	if ort.IsInitialized() {
		return nil
	}
	if r.Library != "" {
		if !filepath.IsAbs(r.Library) {
			return errors.New("EXT_ADAPTER_VALUE_LIBRARY must be the absolute path of ONNX Runtime's shared library")
		}
		ort.SetSharedLibraryPath(r.Library)
	}
	if err := ort.InitializeEnvironment(); err != nil {
		return fmt.Errorf("open ONNX Runtime (EXT_ADAPTER_VALUE_LIBRARY): %w", err)
	}
	return nil
}

// Load loads a model for a device.
func (r *Runtime) Load(path, device string) (tensor.Model, error) {
	if device != "" && !slices.Contains(r.Devices, device) {
		return nil, fmt.Errorf("%w: this provider has no %s", tensor.ErrDevice, device)
	}
	var options map[string]string
	if r.Options != "" {
		if err := json.Unmarshal([]byte(r.Options), &options); err != nil {
			return nil, fmt.Errorf("EXT_ADAPTER_VALUE_OPTIONS must be a JSON object of strings: %w", err)
		}
	}
	if err := r.open(); err != nil {
		return nil, err
	}
	inputs, outputs, err := ort.GetInputOutputInfo(path)
	if err != nil {
		return nil, fmt.Errorf("read the model: %w", err)
	}
	loaded := &model{inputs: inputs}
	for _, input := range inputs {
		if err := float32Tensor("input", input); err != nil {
			return nil, err
		}
		loaded.inputNames = append(loaded.inputNames, input.Name)
	}
	for _, output := range outputs {
		if err := float32Tensor("output", output); err != nil {
			return nil, err
		}
		loaded.outputNames = append(loaded.outputNames, output.Name)
	}
	session, err := ort.NewSessionOptions()
	if err != nil {
		return nil, err
	}
	defer session.Destroy()
	if err := r.Append(session, options); err != nil {
		return nil, fmt.Errorf("%w: %w", tensor.ErrDevice, err)
	}
	if loaded.session, err = ort.NewDynamicAdvancedSession(path, loaded.inputNames, loaded.outputNames, session); err != nil {
		return nil, fmt.Errorf("load the model: %w", err)
	}
	return loaded, nil
}

func float32Tensor(kind string, info ort.InputOutputInfo) error {
	if info.OrtValueType != ort.ONNXTypeTensor || info.DataType != ort.TensorElementDataTypeFloat {
		return fmt.Errorf("%w: %s %q is not a float32 tensor", tensor.ErrInvalid, kind, info.Name)
	}
	return nil
}

type model struct {
	session                 *ort.DynamicAdvancedSession
	inputs                  []ort.InputOutputInfo
	inputNames, outputNames []string
}

func (m *model) Close() error { return m.session.Destroy() }

func (m *model) Infer(inputs []tensor.Tensor) (outputs []tensor.Tensor, err error) {
	if len(inputs) != len(m.inputs) {
		return nil, fmt.Errorf("%w: the model has %d inputs, not %d", tensor.ErrInvalid, len(m.inputs), len(inputs))
	}
	var given []ort.Value
	results := make([]ort.Value, len(m.outputNames))
	defer func() {
		for _, value := range append(given, results...) {
			if value != nil {
				err = errors.Join(err, value.Destroy())
			}
		}
	}()
	for index, input := range inputs {
		if !fits(input.Shape, m.inputs[index].Dimensions) {
			return nil, fmt.Errorf("%w: input %q takes shape %v, not %v", tensor.ErrInvalid, m.inputs[index].Name, m.inputs[index].Dimensions, input.Shape)
		}
		shape := make(ort.Shape, len(input.Shape))
		for i, dim := range input.Shape {
			shape[i] = int64(dim)
		}
		value, err := ort.NewTensor(shape, floats(input.Data))
		if err != nil {
			return nil, fmt.Errorf("make an input tensor: %w", err)
		}
		given = append(given, value)
	}
	if err := m.session.Run(given, results); err != nil {
		return nil, fmt.Errorf("run the model: %w", err)
	}
	total := 0
	for index, result := range results {
		value, ok := result.(*ort.Tensor[float32])
		if !ok {
			return nil, fmt.Errorf("output %q is not a float32 tensor", m.outputNames[index])
		}
		var shape []int
		for _, dim := range value.GetShape() {
			shape = append(shape, int(dim))
		}
		size, err := tensor.ByteSize(shape)
		if err != nil {
			return nil, fmt.Errorf("output %q: %w", m.outputNames[index], err)
		}
		if total += size; total > tensor.MaxBytes {
			return nil, fmt.Errorf("%w: the outputs exceed %d bytes", tensor.ErrInvalid, tensor.MaxBytes)
		}
		outputs = append(outputs, tensor.FromFloat32(shape, value.GetData()))
	}
	return outputs, nil
}

// fits reports whether a shape is one the model takes, where 0 or less is any size.
func fits(shape []int, want ort.Shape) bool {
	return slices.EqualFunc(shape, want, func(got int, want int64) bool { return want <= 0 || int64(got) == want })
}

func floats(data []byte) []float32 {
	values := make([]float32, len(data)/4)
	for i := range values {
		values[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))
	}
	return values
}
