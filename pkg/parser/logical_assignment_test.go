package parser

import (
	"testing"

	"tstypechecker/pkg/ast"
)

func TestLogicalAssignmentOperators(t *testing.T) {
	file, err := ParseCode(`let a; a ??= 1; a ||= 2; a &&= 3;`, "logical-assignment.ts")
	if err != nil {
		t.Fatalf("parse logical assignments: %v", err)
	}

	var operators []string
	for _, stmt := range file.Body {
		if exprStmt, ok := stmt.(*ast.ExpressionStatement); ok {
			if assign, ok := exprStmt.Expression.(*ast.AssignmentExpression); ok {
				operators = append(operators, assign.Operator)
			}
		}
	}
	want := []string{"??=", "||=", "&&="}
	if len(operators) != len(want) {
		t.Fatalf("operators = %#v, want %#v", operators, want)
	}
	for i := range want {
		if operators[i] != want[i] {
			t.Fatalf("operators = %#v, want %#v", operators, want)
		}
	}
}
