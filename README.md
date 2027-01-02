# tab

Ext adapters for browsers and AI.

| Group | Adapters |
| --- | --- |
| Browser engines | `chromium`, `firefox` (shared by the browsers below) |
| Chromium-based browsers | `chrome`, `edge`, `brave`, `vivaldi`, `opera`, `whale`, `arc`, `comet`, `dia`, `atlas`, `helium` |
| Firefox-based browsers | `zen`, `floorp`, `waterfox`, `librewolf` |
| WebKit | `safari` |
| AI providers | `anthropic`, `openai`, `gemini`, `ollama` (`inference` is the contract code they share) |
| Coding agents | `claude_code`, `codex` |
| Model runtimes (`ext.intelligence.tensor/v1`) | `coreml`, `onnxruntime`, `cuda`, `tensorrt`, `openvino` (`tensor` is the code the last three share; `cuda` and `tensorrt` are not tested on an NVIDIA card yet) |
| Display engines (`display.engine/v1`) | `safari_mcp` |

## Relationship to ext

These are [ext](https://github.com/webong/ext) packages. Each directory is one
adapter with its own `ext.json` manifest; ext installs, trusts and invokes it
through the plugin contract. Nothing here is built into ext itself. See ext's
[adapter authoring](https://github.com/webong/ext/blob/main/docs/adapter-authoring.md)
and [package sources](https://github.com/webong/ext/blob/main/docs/source-management.md)
guides.

The history of each adapter was carried over from `webong/ext` when the
adapters moved out of that repository. References like `webong/ext#123` in
older commit messages point at ext's pull requests.

## Development

`go.work` at the root ties the Go modules together:

- Modules here are not tagged; `go.work` resolves them from the tree.
- ext has not tagged several modules these adapters need, so `go.work` pins
  every ext module to one ext commit. Delete that block once ext tags releases.

```sh
go vet ./<adapter>/...
go test ./<adapter>/...
```

## Releasing

The release workflow publishes `openvino`, `cuda` and `tensorrt`. Set the version in the
adapter's `main.go` and `descriptor.json`, merge that, and push the tag `ADAPTER-vX.Y.Z`
(for example `openvino-v0.1.0`). It tests and builds the adapter on each system, packs it with
`scripts/release.sh`, and attaches the archives and their `index.json` to a GitHub release.
Users install it with:

```sh
ext source add ADAPTER https://github.com/xallet/tab/releases/download/ADAPTER-vX.Y.Z/index.json
ext package install --source ADAPTER
ext package trust ADAPTER
```
