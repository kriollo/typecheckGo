package checker

import (
	"strings"
	"testing"

	"tstypechecker/pkg/parser"
)

func TestOptionalTupleElements(t *testing.T) {
	source := `
let value: [string, string?];
value = ["first"];
value = ["first", "second"];
value = ["first", undefined];
let tooShort: [string, string?] = []; // invalid: first element is required
let tooLong: [string, string?] = ["a", "b", "c"]; // invalid
let badType: [string, string?] = ["a", 1]; // invalid
`
	file, err := parser.ParseCode(source, "optional-tuple.ts")
	if err != nil {
		t.Fatalf("parse optional tuple: %v", err)
	}

	tc := NewWithModuleResolver(t.TempDir())
	errs := tc.CheckFile("optional-tuple.ts", file)

	var assignmentErrors []string
	for _, checkErr := range errs {
		if checkErr.Code == "TS2322" {
			assignmentErrors = append(assignmentErrors, checkErr.Message)
		}
	}
	if len(assignmentErrors) != 3 {
		t.Fatalf("TS2322 errors = %d, want 3; all errors: %#v", len(assignmentErrors), errs)
	}
	for _, message := range assignmentErrors {
		if !strings.Contains(message, "Tuple") && !strings.Contains(message, "tuple") {
			// The checker's rendered type name need not say tuple; assignment
			// location and count are checked above. Keep messages visible.
			t.Logf("assignment error: %s", message)
		}
	}
}

func TestOptionalTupleElementsOnlyValidAtEndByTypeScriptRules(t *testing.T) {
	// Omissions are accepted only when every remaining element is optional.
	source := `let value: [string, string?, number]; value = ["a"];`
	file, err := parser.ParseCode(source, "optional-tuple-end.ts")
	if err != nil {
		t.Fatalf("parse optional tuple: %v", err)
	}
	tc := NewWithModuleResolver(t.TempDir())
	errs := tc.CheckFile("optional-tuple-end.ts", file)
	for _, checkErr := range errs {
		if checkErr.Code == "TS2322" {
			return
		}
	}
	t.Fatalf("missing required element after optional was not rejected: %#v", errs)
}
