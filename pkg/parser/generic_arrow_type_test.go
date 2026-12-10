package parser

import (
	"testing"

	"tstypechecker/pkg/ast"
)

func TestParseIdentifierWithGenericsContainingArrowFunctionTypes(t *testing.T) {
	file, err := ParseCode(`
class SessionManager {
    listeners = new Map<string, ((event: SessionEvent) => void)[]>();
    debugMode = false;
}
`, "generic-arrow-type.ts")
	if err != nil {
		t.Fatalf("parse generic arrow type: %v", err)
	}
	classDecl := file.Body[0].(*ast.ClassDeclaration)
	if len(classDecl.Body) != 2 {
		t.Fatalf("class members = %d, want 2", len(classDecl.Body))
	}
}
