package main

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"xallet.app/tab/tensor"
)

// Without an NVIDIA card the provider has to refuse, whatever ONNX Runtime is installed.
func TestProvider(t *testing.T) {
	if os.Getenv("EXT_ADAPTER_VALUE_LIBRARY") == "" {
		t.Skip("set EXT_ADAPTER_VALUE_LIBRARY to ONNX Runtime's shared library")
	}
	model, err := runtime().Load("../onnxruntime/engine/testdata/neg.onnx", "gpu")
	if os.Getenv("EXT_TEST_NVIDIA") == "" {
		if !errors.Is(err, tensor.ErrDevice) {
			t.Fatalf("without a card: %v", err)
		}
		t.Log(err)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	outputs, err := model.Infer([]tensor.Tensor{tensor.FromFloat32([]int{1, 2}, []float32{2, 3})})
	if want := []tensor.Tensor{tensor.FromFloat32([]int{1, 2}, []float32{-2, -3})}; err != nil || !reflect.DeepEqual(outputs, want) {
		t.Errorf("%+v, %v", outputs, err)
	}
}
