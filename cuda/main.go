// Package main runs .onnx models on NVIDIA CUDA as an
// ext.intelligence.tensor/v1 guest. ONNX Runtime and NVIDIA's libraries are installed
// separately: EXT_ADAPTER_VALUE_LIBRARY is the absolute path of ONNX Runtime's GPU build.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	ort "github.com/yalue/onnxruntime_go"
	"xallet.app/tab/onnxruntime/engine"
	"xallet.app/tab/tensor"
)

// Keep these in sync with descriptor.json.
const (
	id      = "cuda"
	version = "0.1.0"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "run" {
		fmt.Fprintln(os.Stderr, "usage: cuda run")
		os.Exit(2)
	}
	if err := tensor.Serve(context.Background(), id, version, runtime()); err != nil {
		fmt.Fprintf(os.Stderr, "cuda: %v\n", err)
		os.Exit(1)
	}
}

func runtime() *engine.Runtime {
	return &engine.Runtime{
		Library: os.Getenv("EXT_ADAPTER_VALUE_LIBRARY"),
		Options: os.Getenv("EXT_ADAPTER_VALUE_OPTIONS"),
		Devices: []string{"gpu"},
		Append:  add,
	}
}

func add(session *ort.SessionOptions, options map[string]string) error {
	provider, err := ort.NewCUDAProviderOptions()
	if err != nil {
		return err
	}
	if err = provider.Update(options); err == nil {
		err = session.AppendExecutionProviderCUDA(provider)
	}
	return errors.Join(err, provider.Destroy())
}
