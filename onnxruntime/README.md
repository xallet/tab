# ONNX Runtime provider

This adapter owns the Windows, Linux and macOS `ext.intelligence.tensor/v1` guests. They expose
the `onnxruntime` provider over Ext JSON lines, verify local model bundles and
artifact hashes, and run bounded inference. CTN chooses the provider and
model; installation does not grant trust.

The guest keeps the last model it used loaded, so a caller that holds one
connection open pays for checking and loading it once. It loads the model again
when the manifest or a model file changes.

A request may name the `device` to run on: `cpu`, the default, and on macOS
`gpu` and `neuralEngine`, through Core ML. Any other device is refused with
`invalid_input`. The Neural Engine computes in 16-bit floats, so its results
differ from the CPU's.

Output shapes don't have to be fixed. All outputs together may take up to 16 MiB.

The projects pin `Ext.ML.Windows` 0.5.0. `build.py` downloads that published
NuGet package from `ext-windows-v0.5.0`, verifies its pinned SHA-256 and restores
its dependencies from NuGet. No project references the Ext workspace. Copy
this entire adapter directory elsewhere to build it independently with Python
3 and the .NET 8 SDK:

```sh
python3 build.py linux-x64 --output out/linux-x64
```

Use `win-x64` for Windows and `osx-arm64` for macOS on Apple silicon, built on
a Mac so that the executable is signed. ONNX Runtime has no build for Intel Macs.
The outputs are `Ext.ML.Linux.Guest`, `Ext.ML.Windows.Guest.exe` and
`Ext.ML.MacOS.Guest`. Native CI builds isolated copies and
tests each guest through CTN. The guest protocol and provider identity remain
unchanged.

Seal the executable using Ext and this adapter’s descriptor:

```sh
ext package pack --descriptor descriptor.json --protocol ext.intelligence.tensor/v1 \
  --os linux --arch amd64 --binary out/linux-x64/Ext.ML.Linux.Guest \
  --output out/onnxruntime.linux-amd64
ext package install out/onnxruntime.linux-amd64
ext package trust onnxruntime
```

For Windows, use `--os windows` and the Windows executable; for
macOS, `--os darwin --arch arm64`. Publish sealed
archives through an Ext package source; see
[registry releases](https://github.com/webong/ext/blob/main/docs/source-management.md#publish-an-adapter-release).

`test.py` checks a built guest: its answers, that a changed model is refused and
a replaced one is loaded. It needs Python 3 only:

```sh
python3 test.py out/linux-x64/Ext.ML.Linux.Guest
```

Self-contained .NET executables extract native libraries before the guest
starts. The host must provide a private writable extraction location through
`DOTNET_BUNDLE_EXTRACT_BASE_DIR`, or the platform default (`HOME` on Linux and macOS,
`TEMP` on Windows). CTN forwards the caller's environment.
