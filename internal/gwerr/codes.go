package gwerr

// JSON-RPC error codes used by the gateway. Negative codes in the -32000
// range are profile extensions; they are not MCP-spec codes (see Risk R3).
const (
	RPCParseError                 = -32700
	RPCInvalidRequest             = -32600
	RPCMethodNotFound             = -32601
	RPCInvalidParams              = -32602
	RPCInternal                   = -32603
	RPCUnauthorized               = -32001
	RPCForbidden                  = -32003
	RPCHeaderMismatch             = -32020
	RPCMissingCapability          = -32021
	RPCUnsupportedProtocolVersion = -32022
	RPCNotFound                   = -32023
)
