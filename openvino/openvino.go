package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"xallet.app/tab/tensor"
)

// deviceNames are the contract's devices by OpenVINO's names.
var deviceNames = map[string]string{"": "CPU", "cpu": "CPU", "gpu": "GPU", "npu": "NPU"}

// elementF32 is ov_element_type_e's F32.
const elementF32 = 4

// openvino is OpenVINO's C library, opened when the first model is loaded.
type openvino struct {
	library   string
	precision string // OpenVINO's inference precision, such as f32; empty for each device's own
	core      uintptr

	coreCreate       func(core *uintptr) int32
	coreReadModel    func(core uintptr, path string, weights uintptr, model *uintptr) int32
	coreCompileModel func(core, model uintptr, device string, properties uintptr, compiled *uintptr) int32
	coreDevices      func(core uintptr, devices *deviceList) int32
	devicesFree      func(devices *deviceList)
	modelFree        func(model uintptr)
	compiledInputs   func(compiled uintptr, count *uintptr) int32
	compiledOutputs  func(compiled uintptr, count *uintptr) int32
	compiledRequest  func(compiled uintptr, request *uintptr) int32
	compiledFree     func(compiled uintptr)
	requestSetInput  func(request, index, tensor uintptr) int32
	requestInfer     func(request uintptr) int32
	requestOutput    func(request, index uintptr, tensor *uintptr) int32
	requestFree      func(request uintptr)
	tensorData       func(tensor uintptr, data *unsafe.Pointer) int32
	tensorShape      func(tensor uintptr, shape *shape) int32
	tensorType       func(tensor uintptr, element *uint32) int32
	tensorFree       func(tensor uintptr)
	shapeFree        func(shape *shape) int32
	lastError        func() string
	tensorCreate     uintptr
	coreSetProperty  uintptr
}

// shape is ov_shape_t.
type shape struct {
	rank int64
	dims *int64
}

// deviceList is ov_available_devices_t.
type deviceList struct {
	names **byte
	size  uintptr
}

func (o *openvino) open() (err error) {
	if o.core != 0 {
		return nil
	}
	if o.library != "" && !filepath.IsAbs(o.library) {
		return errors.New("EXT_ADAPTER_VALUE_LIBRARY must be the absolute path of OpenVINO's C library")
	}
	name := o.library
	if name == "" {
		name = map[string]string{"windows": "openvino_c.dll", "darwin": "libopenvino_c.dylib"}[runtime.GOOS]
		if name == "" {
			name = "libopenvino_c.so"
		}
	} else if err := openDependencies(filepath.Dir(name)); err != nil {
		return err
	}
	library, err := openLibrary(name)
	if err != nil {
		return fmt.Errorf("open OpenVINO's C library (EXT_ADAPTER_VALUE_LIBRARY): %w", err)
	}
	for name, function := range map[string]any{
		"ov_core_create": &o.coreCreate, "ov_core_read_model": &o.coreReadModel, "ov_core_compile_model": &o.coreCompileModel,
		"ov_core_get_available_devices": &o.coreDevices, "ov_available_devices_free": &o.devicesFree, "ov_model_free": &o.modelFree,
		"ov_compiled_model_inputs_size": &o.compiledInputs, "ov_compiled_model_outputs_size": &o.compiledOutputs,
		"ov_compiled_model_create_infer_request": &o.compiledRequest, "ov_compiled_model_free": &o.compiledFree,
		"ov_infer_request_set_input_tensor_by_index": &o.requestSetInput, "ov_infer_request_infer": &o.requestInfer,
		"ov_infer_request_get_output_tensor_by_index": &o.requestOutput, "ov_infer_request_free": &o.requestFree,
		"ov_tensor_data": &o.tensorData, "ov_tensor_get_shape": &o.tensorShape, "ov_tensor_get_element_type": &o.tensorType,
		"ov_tensor_free": &o.tensorFree, "ov_shape_free": &o.shapeFree, "ov_get_last_err_msg": &o.lastError,
	} {
		symbol, err := findSymbol(library, name)
		if err != nil {
			return fmt.Errorf("OpenVINO's C library is too old or damaged: %w", err)
		}
		purego.RegisterFunc(function, symbol)
	}
	if o.tensorCreate, err = findSymbol(library, "ov_tensor_create"); err != nil {
		return err
	}
	if o.coreSetProperty, err = findSymbol(library, "ov_core_set_property"); err != nil {
		return err
	}
	return o.check("start OpenVINO", o.coreCreate(&o.core))
}

// openDependencies opens what the C library needs and the system's loader doesn't
// find in Intel's archives: oneTBB, which has a directory of its own, and on Linux
// OpenVINO itself. Both are in place when OpenVINO is installed another way.
func openDependencies(directory string) error {
	var paths []string
	parent := directory
	for range 4 { // runtime/lib/<arch>[/Release], runtime\bin\<arch>\Release
		parent = filepath.Dir(parent)
		for _, name := range []string{"lib/libtbb.12.dylib", "lib/libtbb.so.12", "bin/tbb12.dll"} {
			paths = append(paths, filepath.Join(parent, "3rdparty", "tbb", filepath.FromSlash(name)))
		}
	}
	linux, err := filepath.Glob(filepath.Join(directory, "libopenvino.so.*"))
	if err != nil {
		return err
	}
	for _, path := range append(paths, linux...) {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if _, err := openLibrary(path); err != nil {
			return fmt.Errorf("open what OpenVINO needs: %w", err)
		}
	}
	return nil
}

func (o *openvino) check(action string, status int32) error {
	if status == 0 {
		return nil
	}
	return fmt.Errorf("%s: OpenVINO error %d: %s", action, status, strings.TrimSpace(o.lastError()))
}

func (o *openvino) devices() ([]string, error) {
	var list deviceList
	if err := o.check("list OpenVINO's devices", o.coreDevices(o.core, &list)); err != nil {
		return nil, err
	}
	defer o.devicesFree(&list)
	var devices []string
	for _, name := range unsafe.Slice(list.names, list.size) {
		devices = append(devices, goString(name))
	}
	return devices, nil
}

func goString(text *byte) string {
	length := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(text), length)) != 0 {
		length++
	}
	return string(unsafe.Slice(text, length))
}

func (o *openvino) Load(path, device string) (tensor.Model, error) {
	name, known := deviceNames[device]
	if !known {
		return nil, fmt.Errorf("%w: OpenVINO has no %s", tensor.ErrDevice, device)
	}
	if err := o.open(); err != nil {
		return nil, err
	}
	devices, err := o.devices()
	if err != nil {
		return nil, err
	}
	// Two of a kind are GPU.0 and GPU.1, and GPU is the first.
	if !slices.ContainsFunc(devices, func(found string) bool { return found == name || strings.HasPrefix(found, name+".") }) {
		return nil, fmt.Errorf("%w: OpenVINO finds no %s here, only %s", tensor.ErrDevice, name, strings.Join(devices, ", "))
	}
	if o.precision != "" {
		if err := o.setProperty(name, "INFERENCE_PRECISION_HINT", o.precision); err != nil {
			return nil, err
		}
	}
	var read uintptr
	if err := o.check("read the model", o.coreReadModel(o.core, path, 0, &read)); err != nil {
		return nil, err
	}
	defer o.modelFree(read)
	loaded := &model{openvino: o}
	if err := o.check("compile the model", o.coreCompileModel(o.core, read, name, 0, &loaded.compiled)); err != nil {
		return nil, err
	}
	if err := errors.Join(
		o.check("count the model's inputs", o.compiledInputs(loaded.compiled, &loaded.inputs)),
		o.check("count the model's outputs", o.compiledOutputs(loaded.compiled, &loaded.outputs)),
		o.check("prepare the model", o.compiledRequest(loaded.compiled, &loaded.request)),
	); err != nil {
		return nil, errors.Join(err, loaded.Close())
	}
	return loaded, nil
}

// setProperty calls a variadic function. Apple's arm64 puts variable arguments on
// the stack, so the other argument registers have to be filled first.
func (o *openvino) setProperty(device, key, value string) error {
	deviceName, keyName, valueName := cString(device), cString(key), cString(value)
	arguments := []uintptr{o.core, address(deviceName)}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		arguments = append(arguments, 0, 0, 0, 0, 0, 0)
	}
	arguments = append(arguments, address(keyName), address(valueName), 0)
	status, _, _ := purego.SyscallN(o.coreSetProperty, arguments...)
	runtime.KeepAlive(deviceName)
	runtime.KeepAlive(keyName)
	runtime.KeepAlive(valueName)
	return o.check("set "+key, int32(status))
}

func cString(text string) []byte { return append([]byte(text), 0) }

func address(text []byte) uintptr { return uintptr(unsafe.Pointer(&text[0])) }

// newTensor makes a float32 tensor. ov_tensor_create takes its shape by value: two
// registers by every calling convention but Windows', which passes a pointer to it.
func (o *openvino) newTensor(dims []int64) (uintptr, error) {
	var created uintptr
	shape := shape{rank: int64(len(dims)), dims: &dims[0]}
	arguments := []uintptr{elementF32, uintptr(len(dims)), uintptr(unsafe.Pointer(&dims[0])), uintptr(unsafe.Pointer(&created))}
	if runtime.GOOS == "windows" {
		arguments = []uintptr{elementF32, uintptr(unsafe.Pointer(&shape)), uintptr(unsafe.Pointer(&created))}
	}
	status, _, _ := purego.SyscallN(o.tensorCreate, arguments...)
	runtime.KeepAlive(dims)
	runtime.KeepAlive(&shape)
	return created, o.check("make an input tensor", int32(status))
}

type model struct {
	openvino          *openvino
	compiled, request uintptr
	inputs, outputs   uintptr
}

func (m *model) Close() error {
	if m.request != 0 {
		m.openvino.requestFree(m.request)
	}
	m.openvino.compiledFree(m.compiled)
	return nil
}

func (m *model) Infer(inputs []tensor.Tensor) ([]tensor.Tensor, error) {
	if uintptr(len(inputs)) != m.inputs {
		return nil, fmt.Errorf("%w: the model has %d inputs, not %d", tensor.ErrInvalid, m.inputs, len(inputs))
	}
	for index, input := range inputs {
		if err := m.setInput(uintptr(index), input); err != nil {
			return nil, err
		}
	}
	if err := m.openvino.check("run the model", m.openvino.requestInfer(m.request)); err != nil {
		return nil, err
	}
	var outputs []tensor.Tensor
	total := 0
	for index := range m.outputs {
		output, err := m.output(index, tensor.MaxBytes-total)
		if err != nil {
			return nil, err
		}
		total += len(output.Data)
		outputs = append(outputs, output)
	}
	return outputs, nil
}

func (m *model) setInput(index uintptr, input tensor.Tensor) error {
	dims := make([]int64, len(input.Shape))
	for i, dim := range input.Shape {
		dims[i] = int64(dim)
	}
	created, err := m.openvino.newTensor(dims)
	if err != nil {
		return err
	}
	defer m.openvino.tensorFree(created) // the request keeps its own reference
	var data unsafe.Pointer
	if err := m.openvino.check("fill an input tensor", m.openvino.tensorData(created, &data)); err != nil {
		return err
	}
	copy(unsafe.Slice((*byte)(data), len(input.Data)), input.Data)
	if err := m.openvino.check("set an input", m.openvino.requestSetInput(m.request, index, created)); err != nil {
		return fmt.Errorf("%w: %w", tensor.ErrInvalid, err)
	}
	return nil
}

func (m *model) output(index uintptr, limit int) (tensor.Tensor, error) {
	o := m.openvino
	var found uintptr
	if err := o.check("read an output", o.requestOutput(m.request, index, &found)); err != nil {
		return tensor.Tensor{}, err
	}
	defer o.tensorFree(found)
	var element uint32
	var size shape
	var data unsafe.Pointer
	if err := errors.Join(
		o.check("read an output's type", o.tensorType(found, &element)),
		o.check("read an output's shape", o.tensorShape(found, &size)),
		o.check("read an output's data", o.tensorData(found, &data)),
	); err != nil {
		return tensor.Tensor{}, err
	}
	defer o.shapeFree(&size)
	if element != elementF32 {
		return tensor.Tensor{}, fmt.Errorf("%w: output %d is not float32", tensor.ErrInvalid, index)
	}
	dims := make([]int, size.rank)
	for i, dim := range unsafe.Slice(size.dims, size.rank) {
		dims[i] = int(dim)
	}
	bytes, err := tensor.ByteSize(dims)
	if err != nil {
		return tensor.Tensor{}, fmt.Errorf("output %d: %w", index, err)
	}
	if bytes > limit {
		return tensor.Tensor{}, fmt.Errorf("%w: the outputs exceed %d bytes", tensor.ErrInvalid, tensor.MaxBytes)
	}
	return tensor.Tensor{Shape: dims, Format: "float32", Data: slices.Clone(unsafe.Slice((*byte)(data), bytes))}, nil
}
