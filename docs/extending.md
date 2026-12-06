# Extending the gateway

How to add a stage, a response hook or a credential source without editing shared wiring.

## Stage

Implement `pipeline.Stage` in your package:

```go
type Stage interface {
    Name() string
    Phase() Phase
    Handle(ctx context.Context, ex *Exchange) error
}
```

Phases: 200 authenticate, 400 transport, 500 authorize, 600 extensions. `Handle` must not call the upstream MCP server. Return a `*gwerr.Error` to reject.

Export a constructor, for example `protocol.NewTransportStage`. `internal/app/wire.go` already calls it. Replace the stub body in your package. Do not edit `wire.go`.

## Response hook

Implement `pipeline.ResponseHook`. `Applies` tells the forwarder whether to buffer. Return false for methods you do not inspect so SSE can stream.

## Credential source

Implement `proxy.CredentialSource`. Inbound `Authorization`, `Cookie` and `Proxy-Authorization` are already stripped. Never copy them from the inbound request.

## Errors

Add a constructor in `internal/gwerr/reasons_<area>.go` and document it in `docs/errors.md` in the `<!-- owner: … -->` block for your workstream.

## Conformance

Edit only `conformance/expect.d/<ws>.txt` (and remove the ID from `pending.txt` when the test should PASS).
