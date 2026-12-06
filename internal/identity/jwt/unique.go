package jwt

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
		return malformed("jwt: invalid JSON")
	}
	if dec.More() {
		return malformed("jwt: trailing JSON")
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
		return malformed("jwt: invalid JSON")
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
				return malformed("jwt: invalid JSON")
			}
			key, ok := keyTok.(string)
			if !ok {
				return malformed("jwt: object key is not a string")
			}
			if _, dup := seen[key]; dup {
				return fail(KindDuplicate, "jwt: duplicate JSON key")
			}
			seen[key] = struct{}{}
			if err := consumeJSONValue(dec); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil || end != json.Delim('}') {
			return malformed("jwt: invalid JSON")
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
			return malformed("jwt: invalid JSON")
		}
		return nil
	default:
		return malformed("jwt: invalid JSON")
	}
}
