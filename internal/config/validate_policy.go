package config

import (
	"bytes"
	"encoding/json"
	"errors"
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
		data, err := os.ReadFile(file)
		if err != nil {
			*errs = append(*errs, FieldError{
				Path:    p,
				Message: "cannot read policy file",
				Hint:    "Create the JSON file before starting the gateway.",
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
