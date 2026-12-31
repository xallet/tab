# Safari MCP display engine

This Go guest implements `display.engine/v1` as the `safari-mcp` package. It
attaches to a Safari MCP server (`safaridriver --mcp`) through a Streamable HTTP
relay that the caller already runs. It never launches `safaridriver` or Safari,
and disconnecting closes only its own HTTP connection. Cymonkey is its first host.

Build, pack and install it from this directory:

```sh
GOWORK=off go build -trimpath -o out/safari-mcp .
ext package pack --descriptor descriptor.json --protocol display.engine/v1 \
  --binary out/safari-mcp --output out/package
ext package install out/package
ext package trust safari-mcp
```

The target is `kind: browser` with one `mcp-streamable-http` endpoint. Options:

| Option | Meaning |
| --- | --- |
| `requestTimeout` | Go duration for one relay request; 30 seconds by default |
| `protocolVersion` | MCP protocol version to negotiate |

An authenticated relay needs a `credentialRef` (and a `tlsRef` for a private CA)
on the endpoint. The host resolves it and sends the headers over the plugin
session; the package reads no credential from its environment. Credentials are
renewed before they expire and are never sent to another origin on a redirect.

The module builds with `GOWORK=off`: `go.work` pins older ext modules than the
published `engine` this package uses.

```sh
GOWORK=off go vet ./... && GOWORK=off go test ./...
```
