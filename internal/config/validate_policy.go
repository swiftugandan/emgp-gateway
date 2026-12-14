package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

func validatePolicies(errs *FieldErrors, servers []Route) {
	for i := range servers {
		file := servers[i].Policy.File
		if file == "" {
			continue
		}
		p := pathf("servers[%d].policy.file", i)
		if !filepath.IsAbs(file) {
			*errs = append(*errs, FieldError{
				Path:    p,
				Message: "must be an absolute filesystem path",
				Hint:    "Point file at a JSON policy document such as /etc/emgp/policy.json.",
			})
			continue
		}
		data, err := readPolicyFile(file)
		if err != nil {
			*errs = append(*errs, FieldError{
				Path:    p,
				Message: "cannot read policy file",
				Hint:    "Create the JSON file before starting the gateway.",
			})
			continue
		}
		if len(data) > PolicyFileMaxBytes {
			*errs = append(*errs, FieldError{
				Path:    p,
				Message: "policy file exceeds 1 MiB",
				Hint:    "Keep servers[].policy.file at or under 1 MiB.",
			})
			continue
		}
		if err := decodePolicyJSON(data); err != nil {
			*errs = append(*errs, FieldError{
				Path:    p,
				Message: "policy file is not valid policy JSON",
				Hint:    "Use the same shape as servers[].policy (default_scopes, tools, prompts, resources, methods).",
			})
		}
	}
}

func readPolicyFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, errors.New("policy file is a directory")
	}
	return io.ReadAll(io.LimitReader(f, PolicyFileMaxBytes+1))
}

func decodePolicyJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var pol Policy
	if err := dec.Decode(&pol); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing JSON after the policy object")
	}
	return nil
}
