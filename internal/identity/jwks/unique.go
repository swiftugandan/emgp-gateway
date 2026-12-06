package jwks

import (
	"bytes"
	"encoding/json"
)

func decodeUnique(data []byte, v any) error {
	if err := rejectDuplicateKeys(data); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fail(KindMalformed, "jwks: invalid JSON")
	}
	if dec.More() {
		return fail(KindMalformed, "jwks: trailing JSON")
	}
	return nil
}

func rejectDuplicateKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	return consumeJSONValue(dec)
}

func consumeJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return fail(KindMalformed, "jwks: invalid JSON")
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch d {
	case '{':
		seen := make(map[string]struct{})
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return fail(KindMalformed, "jwks: invalid JSON")
			}
			key, ok := keyTok.(string)
			if !ok {
				return fail(KindMalformed, "jwks: object key is not a string")
			}
			if _, dup := seen[key]; dup {
				return fail(KindDuplicate, "jwks: duplicate JSON key")
			}
			seen[key] = struct{}{}
			if err := consumeJSONValue(dec); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return fail(KindMalformed, "jwks: invalid JSON")
		}
		return nil
	case '[':
		for dec.More() {
			if err := consumeJSONValue(dec); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim(']') {
			return fail(KindMalformed, "jwks: invalid JSON")
		}
		return nil
	default:
		return fail(KindMalformed, "jwks: invalid JSON")
	}
}
