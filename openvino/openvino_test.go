package main

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"xallet.app/tab/tensor"
)

func TestOpenVINO(t *testing.T) {
	library := os.Getenv("EXT_ADAPTER_VALUE_LIBRARY")
	if library == "" {
		t.Skip("set EXT_ADAPTER_VALUE_LIBRARY to OpenVINO's C library")
	}
	runtime := &openvino{library: library, precision: "f32"}
	for _, path := range []string{"testdata/neg.onnx", "testdata/neg-dynamic.onnx"} {
		for _, device := range []string{"", "cpu"} {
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
			if _, err := model.Infer([]tensor.Tensor{tensor.FromFloat32([]int{1, 1, 2}, []float32{1, 2})}); !errors.Is(err, tensor.ErrInvalid) {
				t.Errorf("%s with another shape: %v", path, err)
			}
			if err := model.Close(); err != nil {
				t.Error(err)
			}
		}
	}
	if _, err := runtime.Load("testdata/neg.onnx", "neuralEngine"); !errors.Is(err, tensor.ErrDevice) {
		t.Errorf("neuralEngine: %v", err)
	}
	if _, err := runtime.Load("go.mod", "cpu"); err == nil {
		t.Error("loaded a file that isn't a model")
	}
	wrong := &openvino{library: library, precision: "f7"}
	if _, err := wrong.Load("testdata/neg.onnx", "cpu"); err == nil {
		t.Error("accepted an unknown precision")
	}
}

func TestLibraryPath(t *testing.T) {
	for _, library := range []string{"libopenvino_c.so", "/nowhere/libopenvino_c.so"} {
		if _, err := (&openvino{library: library}).Load("testdata/neg.onnx", ""); err == nil {
			t.Errorf("opened %s", library)
		}
	}
}
