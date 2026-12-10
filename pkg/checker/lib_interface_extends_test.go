package checker

import (
	"testing"

	"tstypechecker/pkg/ast"
	"tstypechecker/pkg/symbols"
)

func TestRealLibInterfaceInheritanceAndMerging(t *testing.T) {
	tc := New()
	tc.symbolTable = symbols.NewSymbolTable()

	registerRealLibInterface(tc, "Element", []string{"classList", "getAttribute"}, nil)
	registerRealLibInterface(tc, "ElementCSSInlineStyle", []string{"style"}, nil)
	registerRealLibInterface(tc, "HTMLElement", []string{"dataset"}, []string{"Element", "ElementCSSInlineStyle"})
	registerRealLibInterface(tc, "HTMLImageElement", []string{"src"}, []string{"HTMLElement"})
	// Real TypeScript libraries merge repeated interface declarations.
	registerRealLibInterface(tc, "HTMLImageElement", []string{"alt"}, nil)

	typeNode := tc.convertTypeNode(&ast.TypeReference{Name: "HTMLImageElement"})
	for _, property := range []string{"classList", "getAttribute", "style", "dataset", "src", "alt"} {
		if typeNode.Properties[property] == nil {
			t.Fatalf("property %q missing; got %#v", property, typeNode.Properties)
		}
	}
}

func TestExtractLibInterfaceExtendsWithTypeParameters(t *testing.T) {
	tokens := tokenizeLibDTS(`interface NodeListOf<TNode extends Node> extends NodeList, Foo<TNode, (() => void)[]> { item: TNode; }`)
	extendsNames := extractLibInterfaceExtends(tokens[2:])
	// tokenize starts at 'interface'; locate name robustly for this test.
	if len(extendsNames) == 0 {
		t.Fatal("no extends names found")
	}
	if extendsNames[0] != "NodeList" {
		t.Fatalf("first extends = %q, want NodeList; all=%#v", extendsNames[0], extendsNames)
	}
	if len(extendsNames) < 2 || extendsNames[1] != "Foo" {
		t.Fatalf("second extends missing: %#v", extendsNames)
	}
}
