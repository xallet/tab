// Package main runs .onnx models on Intel's OpenVINO as an ext.intelligence.tensor/v1
// guest. OpenVINO is installed separately: EXT_ADAPTER_VALUE_LIBRARY is the absolute
// path of its C library.
package main

import (
	"context"
	"fmt"
	"os"

	"xallet.app/tab/tensor"
)

// Keep these in sync with descriptor.json.
const (
	id      = "openvino"
	version = "0.1.0"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "run" && os.Args[1] != "doctor") {
		fmt.Fprintln(os.Stderr, "usage: openvino run|doctor")
		os.Exit(2)
	}
	runtime := &openvino{library: os.Getenv("EXT_ADAPTER_VALUE_LIBRARY"), precision: os.Getenv("EXT_ADAPTER_VALUE_PRECISION")}
	var err error
	if os.Args[1] == "doctor" {
		err = doctor(runtime)
	} else {
		err = tensor.Serve(context.Background(), id, version, runtime)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "openvino: %v\n", err)
		os.Exit(1)
	}
}

// doctor reports the devices OpenVINO finds.
func doctor(runtime *openvino) error {
	if err := runtime.open(); err != nil {
		return err
	}
	devices, err := runtime.devices()
	if err != nil {
		return err
	}
	fmt.Println("OpenVINO devices:", devices)
	return nil
}
