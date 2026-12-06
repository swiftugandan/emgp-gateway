// Package apps holds MCP Apps fidelity tests.
//
// There is no transformer. The gateway must pass _meta.ui, ui:// URIs,
// MIME type, HTML bytes and CSP metadata through unchanged. Re-encoding
// a UI resource is a bug. The tests in this package fail if any response
// hook applies to tools/list or resources/read and rewrites the body.
package apps
