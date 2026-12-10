package checker

import (
	"testing"

	"tstypechecker/pkg/types"
)

func TestPromiseTypeParameterAssignability(t *testing.T) {
	tc := New()

	promiseOf := func(inner *types.Type) *types.Type {
		return &types.Type{Kind: types.ObjectType, Name: "Promise", TypeParameters: []*types.Type{inner}}
	}

	if !tc.isAssignableTo(promiseOf(types.String), promiseOf(types.String)) {
		t.Fatal("Promise<string> not assignable to Promise<string>")
	}
	if !tc.isAssignableTo(promiseOf(types.String), promiseOf(types.NewUnionType([]*types.Type{types.String, types.Undefined}))) {
		t.Fatal("Promise<string> not assignable to Promise<string | undefined>")
	}
	if tc.isAssignableTo(promiseOf(types.String), promiseOf(types.Number)) {
		t.Fatal("Promise<string> incorrectly assignable to Promise<number>")
	}
	if !tc.isAssignableTo(&types.Type{Kind: types.ObjectType, Name: "Promise"}, promiseOf(types.String)) {
		t.Fatal("Promise without payload info should remain permissive")
	}
}
