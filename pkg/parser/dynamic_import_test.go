package parser

import "testing"

func TestDynamicImportExpression(t *testing.T) {
	for _, source := range []string{
		`import("x");`,
		`const load = () => import("x");`,
		`const load = () => import("x", { with: { type: "json" } });`,
		`const value = await import("x").then((module) => module.default);`,
	} {
		if _, err := ParseCode(source, "dynamic-import.ts"); err != nil {
			t.Fatalf("parse %q: %v", source, err)
		}
	}
}
