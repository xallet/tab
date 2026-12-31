package main

import (
	"encoding/json"
	"time"
)

// The wire of Cymonkey's display.engine/v1 contract, as far as this adapter
// uses it. Cymonkey owns the contract; the host resolves credentials and sends
// the prepared connection material with the target.
const (
	contractName    = "display.engine"
	contractVersion = "v1"

	bridgeVersion = "cymonkey.display-bridge/v1alpha1"

	methodHello        = "hello"
	methodCapabilities = "capabilities"
	methodDescribe     = "describe"
	methodAct          = "act"
	methodEvents       = "events"

	healthHealthy   = "connected"
	healthUnhealthy = "unhealthy"
)

var operations = []string{"inspect", "connect", "call", "authorize", "health", "disconnect", "events", "material"}

type inspection struct {
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type spec struct {
	Source  string          `json:"source,omitempty"`
	Options json.RawMessage `json:"options,omitempty"`
}

type tlsFiles struct {
	CAFile                string `json:"caFile,omitempty"`
	ClientCertificateFile string `json:"clientCertificateFile,omitempty"`
	ClientKeyFile         string `json:"clientKeyFile,omitempty"`
	ServerName            string `json:"serverName,omitempty"`
}

// connection is the prepared material of one endpoint. Headers carry the
// credentials presented to the relay and must not be logged or reported.
type connection struct {
	Headers     map[string]string `json:"headers,omitempty"`
	TLS         *tlsFiles         `json:"tls,omitempty"`
	ExpiresAt   time.Time         `json:"expiresAt,omitempty"`
	TLSRevision uint64            `json:"tlsRevision,omitempty"`
}

type endpoint struct {
	Name       string      `json:"name"`
	Protocol   string      `json:"protocol"`
	URL        string      `json:"url"`
	Connection *connection `json:"connection,omitempty"`
}

type target struct {
	Kind      string     `json:"kind"`
	Endpoints []endpoint `json:"endpoints"`
}

type connectRequest struct {
	Spec   spec   `json:"spec"`
	Target target `json:"target"`
}

type connectResult struct {
	Capabilities []string `json:"capabilities,omitempty"`
	CallerLaunch struct{} `json:"callerLaunch"`
}

type callRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type authorizeRequest struct {
	Action string `json:"action"`
}

type authorizeDecision struct {
	Authorized bool   `json:"authorized"`
	Reason     string `json:"reason,omitempty"`
}

type health struct {
	Status     string    `json:"status"`
	Message    string    `json:"message,omitempty"`
	ObservedAt time.Time `json:"observedAt"`
}

type lifecycleEvent struct {
	Type       string    `json:"type"`
	Status     string    `json:"status,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

type eventsResult struct {
	Cursor string           `json:"cursor"`
	Events []lifecycleEvent `json:"events"`
}

type materialUpdate struct {
	Endpoint   int        `json:"endpoint"`
	Connection connection `json:"connection"`
}

// The semantic methods carried by the call operation.

type hello struct {
	ProtocolVersion string         `json:"protocolVersion"`
	Implementation  implementation `json:"implementation"`
	Features        []string       `json:"features,omitempty"`
}

type implementation struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type effect string

const (
	effectRead     effect = "read"
	effectWrite    effect = "write"
	effectExternal effect = "external"
)

type capabilityDescriptor struct {
	Name        string          `json:"name"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
	Effect      effect          `json:"effect"`
}

type interactionEvent struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurredAt"`
	Data       json.RawMessage `json:"data,omitempty"`
}

type eventQuery struct {
	After string   `json:"after,omitempty"`
	Types []string `json:"types,omitempty"`
	Limit int      `json:"limit,omitempty"`
}

type eventBatch struct {
	Events []interactionEvent `json:"events"`
	Cursor string             `json:"cursor"`
}
