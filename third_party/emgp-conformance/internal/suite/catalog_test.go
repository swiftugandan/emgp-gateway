package suite

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCatalogUsesUniqueIDsAndKnownAutomationStates(t *testing.T) {
	catalog := Catalog()
	if len(catalog) != 51 {
		t.Fatalf("catalog must contain exactly 51 tests; got %d", len(catalog))
	}
	seen := make(map[string]struct{}, len(catalog))
	for _, testCase := range catalog {
		if testCase.ID == "" {
			t.Fatal("catalog contains an empty test ID")
		}
		if _, exists := seen[testCase.ID]; exists {
			t.Fatalf("catalog contains duplicate test ID %q", testCase.ID)
		}
		seen[testCase.ID] = struct{}{}
		switch testCase.Automation {
		case "automated", "conditional", "planned":
		default:
			t.Fatalf("catalog test %q has unknown automation state %q", testCase.ID, testCase.Automation)
		}
	}
	automated, conditional, planned := 0, 0, 0
	for _, testCase := range catalog {
		switch testCase.Automation {
		case "automated":
			automated++
		case "conditional":
			conditional++
		case "planned":
			planned++
		}
	}
	if automated != 19 || conditional != 26 || planned != 6 {
		t.Fatalf("catalog automation counts must stay 19 automated, 26 conditional, 6 planned; got %d/%d/%d", automated, conditional, planned)
	}
}

func TestCommittedCatalogJSONMatchesCatalog(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	path := filepath.Join(filepath.Dir(file), "..", "..", "test-catalog.json")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.MarshalIndent(Catalog(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	if string(got) != string(want) {
		t.Fatalf("test-catalog.json does not match suite.Catalog(); regenerate it from emgp-conformance list --json")
	}
}
