package checker

import (
	"testing"

	"tstypechecker/pkg/parser"
)

func TestDeclarationsInsideIfBranchesUseTheirOwnScope(t *testing.T) {
	source := `
const choose = (value: unknown): string => {
    if (typeof value === "number") {
        const normalized = value.toFixed(2);
        return normalized;
    } else {
        const str = "";
        if (str.length > 0) {
            const trimmed = str.trim();
            return trimmed;
        } else {
            const fallback = "empty";
            return fallback;
        }
    }
};

if (1 === 1) {
    const insideThen = "then";
    insideThen;
} else {
    const insideElse = "else";
    insideElse;
}
`
	file, err := parser.ParseCode(source, "branch-scope.ts")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	tc := NewWithModuleResolver(t.TempDir())
	for _, checkErr := range tc.CheckFile("branch-scope.ts", file) {
		if checkErr.Code == "TS2304" {
			t.Fatalf("declaration inside branch was not bound: %s", checkErr.Error())
		}
	}
}

func TestBranchScopeIsRestoredAfterConditional(t *testing.T) {
	source := `
if (1 === 1) { const onlyInside = true; }
onlyInside;
`
	file, err := parser.ParseCode(source, "branch-scope-restore.ts")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	tc := NewWithModuleResolver(t.TempDir())
	var found bool
	for _, checkErr := range tc.CheckFile("branch-scope-restore.ts", file) {
		if checkErr.Code == "TS2304" && checkErr.Message != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("name leaked outside branch scope")
	}
}
