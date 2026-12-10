package checker

import (
	"testing"

	"tstypechecker/pkg/parser"
)

func TestDynamicImportDoesNotRequireImportBinding(t *testing.T) {
	file, err := parser.ParseCode(`
const load = () => import("x");
import("y");
`, "dynamic-import.ts")
	if err != nil {
		t.Fatalf("parse dynamic imports: %v", err)
	}

	tc := NewWithModuleResolver(t.TempDir())
	for _, checkErr := range tc.CheckFile("dynamic-import.ts", file) {
		if checkErr.Code == "TS2304" && checkErr.Message != "" {
			t.Fatalf("dynamic import treated as unknown identifier: %s", checkErr.Error())
		}
	}
}
