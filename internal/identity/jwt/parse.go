package jwt

import (
	"encoding/base64"
	"encoding/json"
	"strings"
)

// MaxTokenBytes is the compact-JWS size cap (8 KiB).
const MaxTokenBytes = 8 << 10

// Header is the decoded JOSE header of a compact JWS.
type Header struct {
	Alg string
	Typ string
	Kid string
}

// Token is a parsed compact JWS whose signature has not been verified.
type Token struct {
	Header  Header
	signed  string
	payload []byte
	sig     []byte
}

type joseHeader struct {
	Alg  string          `json:"alg"`
	Typ  string          `json:"typ"`
	Kid  string          `json:"kid"`
	Crit json.RawMessage `json:"crit"`
}

// Parse splits a compact JWS and decodes the header and payload JSON.
// It does not verify the signature. Duplicate JSON keys are rejected.
func Parse(compact string) (*Token, error) {
	if len(compact) > MaxTokenBytes {
		return nil, fail(KindOversized, "jwt: token exceeds 8 KiB")
	}
	if compact == "" || strings.ContainsAny(compact, " \t\r\n") {
		return nil, malformed("jwt: not a compact JWS")
	}
	p1 := strings.IndexByte(compact, '.')
	if p1 <= 0 {
		return nil, malformed("jwt: not a compact JWS")
	}
	p2 := strings.IndexByte(compact[p1+1:], '.')
	if p2 < 0 {
		return nil, malformed("jwt: not a compact JWS")
	}
	p2 += p1 + 1
	if strings.IndexByte(compact[p2+1:], '.') >= 0 {
		return nil, malformed("jwt: not a compact JWS")
	}
	hPart, pPart, sPart := compact[:p1], compact[p1+1:p2], compact[p2+1:]
	if hPart == "" || pPart == "" {
		return nil, malformed("jwt: not a compact JWS")
	}
	hb, err := b64decode(hPart)
	if err != nil {
		return nil, malformed("jwt: header is not base64url")
	}
	pb, err := b64decode(pPart)
	if err != nil {
		return nil, malformed("jwt: payload is not base64url")
	}
	sb, err := b64decode(sPart)
	if err != nil {
		return nil, malformed("jwt: signature is not base64url")
	}
	var hdr joseHeader
	if err := decodeUnique(hb, &hdr); err != nil {
		return nil, err
	}
	if err := rejectCrit(hdr.Crit); err != nil {
		return nil, err
	}
	if err := rejectDuplicateKeys(pb); err != nil {
		return nil, err
	}
	var probe any
	if err := decodeUnique(pb, &probe); err != nil {
		return nil, err
	}
	if _, ok := probe.(map[string]any); !ok {
		return nil, malformed("jwt: payload is not a JSON object")
	}
	return &Token{
		Header:  Header{Alg: hdr.Alg, Typ: hdr.Typ, Kid: hdr.Kid},
		signed:  hPart + "." + pPart,
		payload: pb,
		sig:     sb,
	}, nil
}

// UnverifiedIssuer returns the payload iss claim before signature verification.
// It is used only to select a configured JWKS, never as an authentication result.
func (t *Token) UnverifiedIssuer() string {
	if t == nil {
		return ""
	}
	var raw map[string]any
	if err := decodeUnique(t.payload, &raw); err != nil {
		return ""
	}
	s, _ := raw["iss"].(string)
	return s
}

func rejectCrit(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return malformed("jwt: crit must be an array of strings")
	}
	if len(names) > 0 {
		return fail(KindCrit, "jwt: unsupported crit header")
	}
	return nil
}

func b64decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}
