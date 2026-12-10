package parser

import (
	"testing"

	"tstypechecker/pkg/ast"
)

func TestCallExpressionSupportsSpreadArguments(t *testing.T) {
	file, err := ParseCode(`
const args: unknown[] = [];
console.log("prefix", ...args, "suffix", ...[1, 2]);
render(...props, ...extraProps);
`, "spread-call.ts")
	if err != nil {
		t.Fatalf("parse spread call arguments: %v", err)
	}

	var calls []*ast.CallExpression
	for _, stmt := range file.Body {
		if exprStmt, ok := stmt.(*ast.ExpressionStatement); ok {
			if call, ok := exprStmt.Expression.(*ast.CallExpression); ok {
				calls = append(calls, call)
			}
		}
	}
	// The first expression statement is console.log; the second is render.
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(calls))
	}

	logCall := calls[0]
	if len(logCall.Arguments) != 4 {
		t.Fatalf("console.log args = %d, want 4", len(logCall.Arguments))
	}
	if _, ok := logCall.Arguments[1].(*ast.SpreadElement); !ok {
		t.Fatalf("second arg has type %T, want SpreadElement", logCall.Arguments[1])
	}
	if _, ok := logCall.Arguments[3].(*ast.SpreadElement); !ok {
		t.Fatalf("fourth arg has type %T, want SpreadElement", logCall.Arguments[3])
	}

	renderCall := calls[1]
	if len(renderCall.Arguments) != 2 {
		t.Fatalf("render args = %d, want 2", len(renderCall.Arguments))
	}
}

func TestCallExpressionAllowsTrailingComma(t *testing.T) {
	if _, err := ParseCode(`foo(1, 2,);`, "trailing-comma-call.ts"); err != nil {
		t.Fatalf("parse trailing comma call: %v", err)
	}
}
