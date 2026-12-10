package checker

import (
	"testing"

	"tstypechecker/pkg/parser"
)

func TestNonNullAssertionRemovesNullishFromInferredType(t *testing.T) {
	source := `
const value: string | undefined;
const nonNull: string = value!;
const trimmed = value!.trim();
`
	file, err := parser.ParseCode(source, "non-null-checker.ts")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	tc := NewWithModuleResolver(t.TempDir())
	for _, checkErr := range tc.CheckFile("non-null-checker.ts", file) {
		if checkErr.Code == "TS2322" || checkErr.Code == "TS18046" || checkErr.Code == "TS2339" {
			t.Fatalf("non-null assertion did not remove nullish: %s", checkErr.Error())
		}
	}
}
