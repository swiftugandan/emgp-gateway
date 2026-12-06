package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Digest is SHA-256 of the canonical config JSON with inline secrets removed.
// Env and file names stay. Resolved secret values are never stored on Config.
func (c *Config) Digest() string {
	if c == nil {
		return ""
	}
	copy := *c
	copy.Servers = append([]Route(nil), c.Servers...)
	for i := range copy.Servers {
		copy.Servers[i].Upstream.Credential.Value = ""
	}
	b, err := json.Marshal(copy)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
