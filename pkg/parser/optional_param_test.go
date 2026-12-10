package parser

import (
	"testing"

	"tstypechecker/pkg/ast"
)

func TestOptionalFunctionParameter(t *testing.T) {
	file, err := ParseCode(`function x(config?: Partial<WebSocketConfig>, other: string = "x") { }`, "optional-param.ts")
	if err != nil {
		t.Fatalf("parse optional parameter: %v", err)
	}
	fn := file.Body[0].(*ast.FunctionDeclaration)
	if len(fn.Params) != 2 {
		t.Fatalf("params = %d, want 2", len(fn.Params))
	}
	if !fn.Params[0].Optional {
		t.Fatal("config? was not marked optional")
	}
	if !fn.Params[1].Optional {
		t.Fatal("parameter with default was not marked optional")
	}
}

func TestOptionalArrowParameter(t *testing.T) {
	file, err := ParseCode(`const authenticate = (userId: string, userData?: unknown): boolean => true;`, "optional-arrow-param.ts")
	if err != nil {
		t.Fatalf("parse optional arrow parameter: %v", err)
	}
	decl := file.Body[0].(*ast.VariableDeclaration)
	fn := decl.Decls[0].Init.(*ast.ArrowFunctionExpression)
	if len(fn.Params) != 2 || !fn.Params[1].Optional {
		t.Fatalf("optional arrow parameter not marked: %#v", fn.Params)
	}
}
