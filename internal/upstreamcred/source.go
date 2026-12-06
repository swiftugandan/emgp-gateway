package upstreamcred

import (
	"fmt"
	"os"
	"strings"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
)

// New returns a CredentialSource for the route's upstream credential.
func New(cred config.Credential) (proxy.CredentialSource, error) {
	switch cred.Type {
	case "", "none":
		return proxy.NewNone(), nil
	case "static":
		return newStatic(cred)
	case "oauth_client_credentials":
		return newOAuth(cred)
	default:
		return nil, fmt.Errorf("upstreamcred: unknown type %q", cred.Type)
	}
}

func secretValue(envName, fileName string) (string, error) {
	if envName != "" {
		v, ok := os.LookupEnv(envName)
		if !ok {
			return "", fmt.Errorf("upstreamcred: environment variable %s is not set", envName)
		}
		v = strings.TrimRight(v, "\r\n")
		if v == "" {
			return "", fmt.Errorf("upstreamcred: environment variable %s is empty", envName)
		}
		return v, nil
	}
	if fileName == "" {
		return "", fmt.Errorf("upstreamcred: secret reference is missing")
	}
	b, err := os.ReadFile(fileName)
	if err != nil {
		return "", fmt.Errorf("upstreamcred: reading secret file: %w", err)
	}
	v := strings.TrimRight(string(b), "\r\n")
	if v == "" {
		return "", fmt.Errorf("upstreamcred: secret file is empty")
	}
	return v, nil
}
