package parser

import (
	"testing"

	"tstypechecker/pkg/ast"
)

func TestLabeledTupleElements(t *testing.T) {
	file, err := ParseCode(`type Events = {
    first: [documento: Documento];
    second: [documentoId?: number];
    third: [name: string, value?: number, ...rest: string[]];
}`, "labeled-tuple.ts")
	if err != nil {
		t.Fatalf("parse labeled tuples: %v", err)
	}

	alias := file.Body[0].(*ast.TypeAliasDeclaration)
	obj := alias.TypeAnnotation.(*ast.ObjectTypeLiteral)
	if len(obj.Members) != 3 {
		t.Fatalf("members = %d, want 3", len(obj.Members))
	}
	second := obj.Members[1].(ast.InterfaceProperty).Value.(*ast.TupleType)
	if len(second.OptionalElements) != 1 || !second.OptionalElements[0] {
		t.Fatalf("optional labels not preserved: %#v", second.OptionalElements)
	}
	third := obj.Members[2].(ast.InterfaceProperty).Value.(*ast.TupleType)
	if len(third.Elements) != 3 {
		t.Fatalf("third tuple elements = %d, want 3", len(third.Elements))
	}
}
