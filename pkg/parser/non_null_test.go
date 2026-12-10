package parser

import "testing"

func TestNonNullAssertionInMemberAndCallChains(t *testing.T) {
	source := `
const a: { b: number } | undefined;
const x = a!.b;
const y = a!.b.toFixed();
const fn: (() => void) | undefined;
fn!();
fn!.toString();
const z = fn!();
a!.b!;
`
	if _, err := ParseCode(source, "non-null.ts"); err != nil {
		t.Fatalf("parse non-null assertions: %v", err)
	}
}
