package engine

import (
	"errors"
	"os"
	"reflect"
	"testing"

	ort "github.com/yalue/onnxruntime_go"
	"xallet.app/tab/tensor"
)

// The engine is the same for every execution provider, so ONNX Runtime's own CPU one checks it.
func TestRuntime(t *testing.T) {
	library := os.Getenv("EXT_ADAPTER_VALUE_LIBRARY")
	if library == "" {
		t.Skip("set EXT_ADAPTER_VALUE_LIBRARY to ONNX Runtime's shared library")
	}
	var got map[string]string
	runtime := &Runtime{
		Library: library, Options: `{"device_id":"1"}`, Devices: []string{"gpu"},
		Append: func(_ *ort.SessionOptions, options map[string]string) error { got = options; return nil },
	}
	for _, path := range []string{"testdata/neg.onnx", "testdata/neg-dynamic.onnx"} {
		for _, device := range []string{"", "gpu"} {
			model, err := runtime.Load(path, device)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []float32{2, -5} {
				outputs, err := model.Infer([]tensor.Tensor{tensor.FromFloat32([]int{1, 2}, []float32{value, 3})})
				want := []tensor.Tensor{tensor.FromFloat32([]int{1, 2}, []float32{-value, -3})}
				if err != nil || !reflect.DeepEqual(outputs, want) {
					t.Errorf("%s: %+v, %v", path, outputs, err)
				}
			}
			if _, err := model.Infer(nil); !errors.Is(err, tensor.ErrInvalid) {
				t.Errorf("%s without its input: %v", path, err)
			}
			if _, err := model.Infer([]tensor.Tensor{tensor.FromFloat32([]int{2, 1}, []float32{1, 2})}); !errors.Is(err, tensor.ErrInvalid) {
				t.Errorf("%s with another shape: %v", path, err)
			}
			if err := model.Close(); err != nil {
				t.Error(err)
			}
		}
	}
	if !reflect.DeepEqual(got, map[string]string{"device_id": "1"}) {
		t.Errorf("the execution provider got %v", got)
	}
	if _, err := runtime.Load("testdata/neg.onnx", "cpu"); !errors.Is(err, tensor.ErrDevice) {
		t.Errorf("cpu: %v", err)
	}
	if _, err := runtime.Load("go.mod", ""); err == nil {
		t.Error("loaded a file that isn't a model")
	}
	runtime.Append = func(*ort.SessionOptions, map[string]string) error { return errors.New("no such card") }
	if _, err := runtime.Load("testdata/neg.onnx", ""); !errors.Is(err, tensor.ErrDevice) {
		t.Errorf("without the hardware: %v", err)
	}
	runtime.Options = "device_id=1"
	if _, err := runtime.Load("testdata/neg.onnx", ""); err == nil {
		t.Error("accepted options that aren't JSON")
	}
}
