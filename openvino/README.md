# OpenVINO provider

Runs `.onnx` models on Intel's [OpenVINO](https://docs.openvino.ai) as the
`openvino` provider of `ext.intelligence.tensor/v1`. It checks a model against its
manifest, keeps the last one loaded, and never runs on another device than the one
asked for.

| `device` | OpenVINO's device |
| --- | --- |
| none, `cpu` | `CPU` |
| `gpu` | `GPU`, an Intel graphics card or chip |
| `npu` | `NPU` |

A device that OpenVINO doesn't find is refused with `invalid_input`, and so is
`neuralEngine`.

## Install

For Linux (x64, ARM), macOS (Apple silicon) and Windows (x64):

```sh
ext source add openvino https://github.com/xallet/tab/releases/download/openvino-v0.1.0/index.json
ext package install --source openvino
ext package trust openvino
```

## OpenVINO itself

The adapter has no OpenVINO in it. Install it from
[Intel's archives](https://storage.openvinotoolkit.org/repositories/openvino/packages/)
or a package manager, and give the adapter its settings:

| Setting | Read as | |
| --- | --- | --- |
| `library` | `EXT_ADAPTER_VALUE_LIBRARY` | The absolute path of OpenVINO's C library: `libopenvino_c.so`, `libopenvino_c.dylib` or `openvino_c.dll`. Without it, the system's loader looks for that name |
| `precision` | `EXT_ADAPTER_VALUE_PRECISION` | The precision to compute in, such as `f32`. Without it, OpenVINO chooses for the device: 16-bit on GPUs and on ARM, whose results differ a little |

In an unpacked archive the library is in `runtime/lib/<architecture>`, or
`runtime\bin\<architecture>\Release` on Windows. The adapter finds the oneTBB in
the archive by itself, so `setupvars` isn't needed.

```sh
EXT_ADAPTER_VALUE_LIBRARY=/opt/intel/openvino/runtime/lib/intel64/libopenvino_c.so ./ext-openvino doctor
```

prints the devices OpenVINO finds.

## Build and test

```sh
CGO_ENABLED=0 go build -trimpath -o out/ext-openvino ./openvino
ext package pack --descriptor openvino/descriptor.json --protocol ext.intelligence.tensor/v1 \
  --os linux --arch amd64 --binary out/ext-openvino --output out/openvino.linux-amd64

EXT_ADAPTER_VALUE_LIBRARY=/absolute/path/to/libopenvino_c.so go test ./openvino
```

Without the setting, the tests that need OpenVINO are skipped.
