package authz

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type Operation struct {
	RouteID string
	Method  string
	Name    string
}

// Authorizer checks that the principal has the scopes for (route, method, name).
// A nil principal must produce 401 missing_token. Lacking scope must produce
// 403 insufficient_scope. Any internal error must deny (fail closed).
type Authorizer interface {
	Authorize(ctx context.Context, p *identity.Principal, op Operation, route *config.Route) error
}

// PolicySource supplies the live policy document used to evaluate a request.
// Load is called on every decision. A load or parse failure is unavailability
// and must deny before upstream.
type PolicySource interface {
	Load(ctx context.Context) (config.Policy, error)
}

// FilePolicySource re-reads a JSON policy document from Path on every Load.
type FilePolicySource struct {
	Path string
}

func (s FilePolicySource) Load(ctx context.Context) (config.Policy, error) {
	if err := ctx.Err(); err != nil {
		return config.Policy{}, err
	}
	return LoadPolicyFile(s.Path)
}

// LoadPolicyFile reads a JSON policy document. The file is the live source of
// truth: a missing, unreadable, oversized or invalid document is an error.
func LoadPolicyFile(path string) (config.Policy, error) {
	if path == "" {
		return config.Policy{}, fmt.Errorf("policy file path is empty")
	}
	f, err := os.Open(path)
	if err != nil {
		return config.Policy{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return config.Policy{}, err
	}
	if st.IsDir() {
		return config.Policy{}, fmt.Errorf("policy file %q is a directory", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, config.PolicyFileMaxBytes+1))
	if err != nil {
		return config.Policy{}, err
	}
	if len(data) > config.PolicyFileMaxBytes {
		return config.Policy{}, fmt.Errorf("policy file %q exceeds %d bytes", path, config.PolicyFileMaxBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var pol config.Policy
	if err := dec.Decode(&pol); err != nil {
		return config.Policy{}, fmt.Errorf("parse policy file %q: %w", path, err)
	}
	if dec.More() {
		return config.Policy{}, fmt.Errorf("parse policy file %q: trailing JSON", path)
	}
	pol.File = ""
	return pol, nil
}
