package cmd

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"tstypechecker/pkg/checker"
)

func TestRenderErrorsJSONRendersEmptyArrayForNoErrors(t *testing.T) {
	for _, input := range [][]checker.TypeError{nil, {}} {
		rendered, err := renderErrorsJSON(input)
		if err != nil {
			t.Fatalf("render empty JSON: %v", err)
		}
		if rendered != "[]" {
			t.Fatalf("empty diagnostics should render as [] got: %q", rendered)
		}
	}
}

func TestRenderErrorsJSONProducesValidJSONForEscapes(t *testing.T) {
	input := []checker.TypeError{{
		File:     `C:\proyectos\versaBOT\src\ejemplo.ts`,
		Line:     12,
		Column:   34,
		Message:  "Cannot find name 'x'.\nSuggestion: \\' \\x \\u1234 \"quoted\" \\path",
		Code:     "TS2304",
		Severity: "error",
	}}

	rendered, err := renderErrorsJSON(input)
	if err != nil {
		t.Fatalf("render JSON: %v", err)
	}
	if !json.Valid([]byte(rendered)) {
		t.Fatalf("rendered output is not valid JSON:\n%s", rendered)
	}
	for _, key := range []string{`"file"`, `"line"`, `"column"`, `"message"`, `"code"`, `"severity"`} {
		if !strings.Contains(rendered, key) {
			t.Fatalf("rendered JSON missing key %s:\n%s", key, rendered)
		}
	}
	for _, key := range []string{`"File"`, `"Line"`, `"Column"`, `"Message"`, `"Code"`, `"Severity"`} {
		if strings.Contains(rendered, key) {
			t.Fatalf("rendered JSON contains non-schema key %s:\n%s", key, rendered)
		}
	}

	var decoded []checker.TypeError
	if err := json.Unmarshal([]byte(rendered), &decoded); err != nil {
		t.Fatalf("unmarshal rendered JSON: %v\n%s", err, rendered)
	}
	if !reflect.DeepEqual(decoded, input) {
		t.Fatalf("round trip mismatch:\n got: %#v\nwant: %#v\nrendered:\n%s", decoded, input, rendered)
	}
}
