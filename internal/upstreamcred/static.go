package upstreamcred

import (
	"context"
	"fmt"
	"net/http"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

type staticSource struct {
	header    string
	prefix    string
	valueEnv  string
	valueFile string
}

func newStatic(cred config.Credential) (*staticSource, error) {
	if cred.ValueEnv == "" && cred.ValueFile == "" {
		return nil, fmt.Errorf("upstreamcred: static credential needs value_env or value_file")
	}
	header := cred.Header
	if header == "" {
		header = "Authorization"
	}
	prefix := cred.Prefix
	if prefix == "" && http.CanonicalHeaderKey(header) == "Authorization" {
		prefix = "Bearer "
	}
	return &staticSource{
		header:    header,
		prefix:    prefix,
		valueEnv:  cred.ValueEnv,
		valueFile: cred.ValueFile,
	}, nil
}

func (s *staticSource) Name() string { return "static" }

func (s *staticSource) Apply(_ context.Context, out *http.Request, _ *identity.Principal) error {
	if out == nil {
		return fmt.Errorf("upstreamcred: nil request")
	}
	v, err := secretValue(s.valueEnv, s.valueFile)
	if err != nil {
		return err
	}
	out.Header.Set(s.header, s.prefix+v)
	return nil
}
