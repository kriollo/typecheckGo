package checker

import (
	"testing"

	"tstypechecker/pkg/parser"
)

// Structurally different object types must not share a cached assignability result.
func TestAssignabilityCacheDistinguishesPropertyTypes(t *testing.T) {
	source := `
const s1: { x: string } = { x: "s" };
const n1: { x: number } = { x: "s" };
`
	file, err := parser.ParseCode(source, "assign-cache.ts")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	tc := NewWithModuleResolver(t.TempDir())
	errs := tc.CheckFile("assign-cache.ts", file)
	if len(errs) != 1 || errs[0].Code != "TS2322" {
		t.Fatalf("expected one TS2322, got: %+v", errs)
	}
}
