package checker

import (
	"reflect"
	"testing"
)

func TestLibReferencesInSource(t *testing.T) {
	source := `
// not a triple slash reference lib="nope"
/// <reference no-default-lib="true"/>
/// <reference lib="es5" />
///   <reference   lib='es2015.core'   />
/// <reference path="other.d.ts" lib="es2015.collection" />
/// <reference data-lib="nope" lib="es2015.symbol" />
/// <reference lib="unterminated />
`
	got := libReferencesInSource(source)
	want := []string{"es5", "es2015.core", "es2015.collection", "es2015.symbol"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("references = %#v, want %#v", got, want)
	}
}

func TestQuotedAttributeDoesNotMatchNamePrefix(t *testing.T) {
	if got, ok := quotedAttribute(`<reference data-lib="wrong" lib="right"`, "lib"); !ok || got != "right" {
		t.Fatalf("quotedAttribute = %q, %v", got, ok)
	}
}
