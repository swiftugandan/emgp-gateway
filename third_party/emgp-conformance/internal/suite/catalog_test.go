package suite

import "testing"

func TestCatalogUsesUniqueIDsAndKnownAutomationStates(t *testing.T) {
	seen := make(map[string]struct{}, len(Catalog()))
	for _, testCase := range Catalog() {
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
}
