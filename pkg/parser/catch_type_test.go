package parser

import "testing"

func TestCatchParameterTypeAnnotation(t *testing.T) {
	for _, source := range []string{
		`try { } catch (e: any) { }`,
		`try { } catch (e: unknown) { }`,
		`try { } catch (e: Error) { }`, // permissive parsing; TypeScript restricts runtime checking
	} {
		if _, err := ParseCode(source, "catch-type.ts"); err != nil {
			t.Fatalf("parse %q: %v", source, err)
		}
	}
}
