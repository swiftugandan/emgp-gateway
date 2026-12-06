package config

import "testing"

func TestUnexportedValidateHelpers(t *testing.T) {
	var errs FieldErrors
	validateAddr(&errs, "x", "", false)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	e := FieldError{Path: "a", Message: "b"}
	if e.Error() != "a: b" {
		t.Fatal(e.Error())
	}
	var d Duration
	if err := d.UnmarshalJSON([]byte(`""`)); err != nil || d != 0 {
		t.Fatal(err, d)
	}
	s := NewSnapshot(nil)
	if s.Load() != nil {
		t.Fatal("nil snapshot")
	}
}

func TestValidateStateNilAndEnvName(t *testing.T) {
	var errs FieldErrors
	validateState(&errs, nil)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if validEnvName("") || validEnvName("1ABC") || validEnvName("EMGP-KEYS") {
		t.Fatal("invalid names accepted")
	}
	if !validEnvName("EMGP_CURSOR_KEYS") || !validEnvName("_X") {
		t.Fatal("valid names rejected")
	}
}

func TestValidateAbsURLEdges(t *testing.T) {
	var errs FieldErrors
	validateAbsURL(&errs, "u", "not a url", false)
	validateAbsURL(&errs, "u", "https://example.com/x#frag", false)
	validateAbsURL(&errs, "u", "", true)
	if len(errs) < 3 {
		t.Fatal(errs)
	}
}
