package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// denialCheck is one audit assertion. It runs only when id is in the ledger
// (conformance/expect.d, not pending.txt). rpcID is the JSON-RPC id the
// runner sends on the denied call. AUTHZ-01 expects missing_token, the
// anonymous protected-tool reason named in docs/errors.md.
type denialCheck struct {
	id     string
	rpcID  string
	reason string
}

var denialChecks = []denialCheck{
	{"CORE-01", "core-01-unsupported", "unsupported_protocol_version"},
	{"CORE-05", "core-05-header-mismatch", "header_mismatch"},
	{"CORE-06", "core-06-too-large", "request_too_large"},
	{"CORE-13", "core-13-protocol-header-mismatch", "header_mismatch"},
	{"CORE-14", "core-14-missing-protocol-header", "header_missing"},
	{"CORE-15", "core-15-missing-method-header", "header_missing"},
	{"CORE-16", "core-16-missing-name-header", "header_missing"},
	{"CORE-17", "core-17-name-header-mismatch", "header_mismatch"},
	{"CORE-18", "core-18-resource-name-mismatch", "header_mismatch"},
	{"AUTHZ-01", "authz-01-anonymous-direct-call", "missing_token"},
	{"AUTHN-02", "authn-02-expired", "invalid_token"},
	{"AUTHN-03", "authn-03-wrong-issuer", "invalid_token"},
	{"AUTHN-04", "authn-04-wrong-audience", "invalid_token"},
	{"AUTHN-05", "authn-05-insufficient-scope", "insufficient_scope"},
	{"AUTHN-06", "authn-06-invalid-signature", "invalid_token"},
	{"AUTHN-07", "authn-07-unknown-kid", "invalid_token"},
	{"AUTHZ-EMA-03", "authz-ema-03-raw-id-jag", "invalid_token"},
	{"TASK-02", "task-02-other-principal-read", "task_not_owned"},
	{"EVENT-02", "event-02-cross-principal", "cursor_not_owned"},
	{"SKILL-02", "skill-02-traversal", "unsafe_resource_uri"},
}

// jwtShaped matches a compact JWS (header.payload.signature) anywhere in the
// audit file. The matched text is never copied into gate output.
var jwtShaped = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)

type auditEvent struct {
	RPCID          string `json:"rpc_id"`
	Outcome        string `json:"outcome"`
	Reason         string `json:"reason"`
	UpstreamCalled bool   `json:"upstream_called"`
}

func checkAudit(path string, expect map[string]bool) (note string, problems []string) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: --audit is an operator path, same as --report.
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", []string{fmt.Sprintf("audit: %s: file not found", path)}
		}
		return "", []string{fmt.Sprintf("audit: %s: %v", path, err)}
	}
	if jwtShaped.Match(raw) {
		problems = append(problems, "audit: JWT-shaped string in audit file")
	}
	events, err := parseAudit(raw)
	if err != nil {
		problems = append(problems, "audit: "+err.Error())
	}
	var checked []string
	for _, d := range denialChecks {
		if !expect[d.id] {
			continue
		}
		checked = append(checked, d.id)
		if err == nil {
			problems = append(problems, checkDenial(events, d)...)
		}
	}
	if len(checked) == 0 {
		note = fmt.Sprintf("File `%s`. No denial ids from the ledger were selected.\n", path)
	} else {
		note = fmt.Sprintf("File `%s`. Denial ids checked: %s.\n", path, strings.Join(checked, ", "))
	}
	return note, problems
}

func checkDenial(events []auditEvent, d denialCheck) []string {
	var denies []auditEvent
	for _, e := range events {
		if e.RPCID == d.rpcID && e.Outcome == "deny" {
			denies = append(denies, e)
		}
	}
	if len(denies) != 1 {
		return []string{fmt.Sprintf("audit %s: expected exactly one deny event for rpc_id %s, found %d", d.id, d.rpcID, len(denies))}
	}
	ev := denies[0]
	var problems []string
	if ev.Reason != d.reason {
		problems = append(problems, fmt.Sprintf("audit %s: reason %q, want %q", d.id, ev.Reason, d.reason))
	}
	if ev.UpstreamCalled {
		problems = append(problems, fmt.Sprintf("audit %s: upstream_called true, want false", d.id))
	}
	return problems
}

func parseAudit(raw []byte) ([]auditEvent, error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	var out []auditEvent
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev auditEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("line %d: invalid JSON", lineNo)
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
