# CUDA provider

> **Not tested on an NVIDIA card yet**, and not built on Windows. What has been checked is that
> it refuses a machine where CUDA can't start. Run the card test [below](#build-and-test)
> before you rely on it.

Runs `.onnx` models on an NVIDIA card with CUDA, as the `cuda` provider of
`ext.intelligence.tensor/v1`. It checks a model against its manifest and keeps the last
one loaded.

The only device is `gpu`, which is also the default; any other is refused with
`invalid_input`, and so is a machine where CUDA can't start. ONNX Runtime still runs on
the CPU the parts of a model that the card can't.

## Install

For Linux and Windows (x64):

```sh
ext source add cuda https://github.com/xallet/tab/releases/download/cuda-v0.1.0/index.json
ext package install --source cuda
ext package trust cuda
```

## What it needs

The adapter has none of NVIDIA's or Microsoft's libraries in it. Install the driver and
CUDA with cuDNN, and unpack the
[GPU build of ONNX Runtime](https://github.com/microsoft/onnxruntime/releases) for that
CUDA version. Then give the adapter its settings:

| Setting | Read as | |
| --- | --- | --- |
| `library` | `EXT_ADAPTER_VALUE_LIBRARY` | The absolute path of ONNX Runtime's shared library: `libonnxruntime.so` or `onnxruntime.dll`, with its `providers` libraries beside it |
| `options` | `EXT_ADAPTER_VALUE_OPTIONS` | A JSON object of strings: [the execution provider's options](https://onnxruntime.ai/docs/execution-providers/CUDA-ExecutionProvider.html), such as `{"device_id":"1"}` |

The system's loader has to find NVIDIA's libraries. A host such as Cymonkey doesn't pass
`LD_LIBRARY_PATH` on, so on Linux list their directory in `/etc/ld.so.conf.d` and run
`ldconfig`.

## Build and test

It is built with cgo, on the system it is for:

```sh
go build -trimpath -o out/ext-cuda ./cuda
ext package pack --descriptor cuda/descriptor.json --protocol ext.intelligence.tensor/v1 \
  --os linux --arch amd64 --binary out/ext-cuda --output out/cuda.linux-amd64

export EXT_ADAPTER_VALUE_LIBRARY=/absolute/path/to/libonnxruntime.so
go test ./onnxruntime/engine ./cuda                    # without a card: it has to refuse
EXT_TEST_NVIDIA=1 go test ./cuda                       # with one: it has to run
```

The session code is `onnxruntime/engine`, which `cuda` and `tensorrt` share.
