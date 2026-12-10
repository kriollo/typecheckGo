package checker

import (
	"testing"

	"tstypechecker/pkg/ast"
	"tstypechecker/pkg/symbols"
	"tstypechecker/pkg/types"
)

func TestResolveImportedConstructionWhenResolvedTypeIsUnknown(t *testing.T) {
	newExpr := &ast.NewExpression{Callee: &ast.Identifier{Name: "NodeRegistry"}}
	varDecl := &ast.VariableDeclaration{
		Decls: []*ast.VariableDeclarator{{
			ID:   &ast.Identifier{Name: "nodeRegistry"},
			Init: newExpr,
		}},
	}
	symbol := &symbols.Symbol{
		Name:         "nodeRegistry",
		Type:         symbols.VariableSymbol,
		Node:         varDecl,
		ResolvedType: types.Unknown, // shallow module scanner placeholder
	}

	t.Run("permissive fallback when class shape is unavailable", func(t *testing.T) {
		tc := New()
		resolved := tc.resolveImportedType(symbol)
		if resolved.Kind != types.AnyType {
			t.Fatalf("resolved type = %v, want any", resolved.Kind)
		}
	})

	t.Run("real class instance when constructor is known", func(t *testing.T) {
		tc := New()
		instanceType := types.NewObjectType("NodeRegistry", map[string]*types.Type{
			"registerLoader": types.NewFunctionType(nil, types.Void),
		})
		tc.varTypeCache["NodeRegistry"] = types.NewFunctionType(nil, instanceType)

		resolved := tc.resolveImportedType(symbol)
		if resolved != instanceType {
			t.Fatalf("resolved type = %#v, want class instance %#v", resolved, instanceType)
		}
	})
}
