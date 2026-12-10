package checker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tstypechecker/pkg/ast"
	"tstypechecker/pkg/parser"
	"tstypechecker/pkg/symbols"
)

func TestLoadRealTypeScriptLibsFromTypeScriptInstallation(t *testing.T) {
	root := t.TempDir()
	libDir := filepath.Join(root, "node_modules", "typescript", "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}

	libES5 := `
interface String {
    readonly length: number;
    charAt(pos: number): string;
    toUpperCase(): string;
    /** Modern syntax in comments and unrelated types must not break scanning. */
    slice(start?: number, end?: number): string;
    [Symbol.iterator](): IterableIterator<string>;
}
declare var String: StringConstructor;
interface StringConstructor {
    new (value?: any): String;
    (value?: any): string;
    fromCharCode(...codes: number[]): string;
}
interface Number { toFixed(fractionDigits?: number): string; }
declare var Number: NumberConstructor;
interface NumberConstructor { (value?: any): number; MAX_SAFE_INTEGER: number; }
interface Error { name: string; message: string; stack?: string; }
declare var Error: ErrorConstructor;
interface ErrorConstructor { new (message?: string): Error; (message?: string): Error; }
type Complex = [string, string?] | (string extends number ? never : { [K in keyof string]: string });
`
	libDOM := `
interface Window {
    readonly document: Document;
    alert(message?: any): void;
    requestAnimationFrame(callback: FrameRequestCallback): number;
}
interface Document {
    createElement(tagName: string): HTMLElement;
    querySelector(selectors: string): HTMLElement | null;
}
interface HTMLElement { appendChild(child: HTMLElement): HTMLElement; }
declare var window: Window & typeof globalThis;
declare var document: Document;
declare var console: Console;
interface Console { log(...data: any[]): void; }
`
	if err := os.WriteFile(filepath.Join(libDir, "lib.es5.d.ts"), []byte(libES5), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "lib.dom.d.ts"), []byte(libDOM), 0o644); err != nil {
		t.Fatal(err)
	}

	tc := NewWithModuleResolver(root)
	tc.SetLibs([]string{"lib.es5.d.ts", "lib.dom.d.ts"})

	for _, name := range []string{"String", "Number", "Error", "window", "document", "console"} {
		if _, ok := tc.symbolTable.ResolveSymbol(name); !ok {
			t.Fatalf("global %q was not loaded from real libs", name)
		}
		if _, ok := tc.globalEnv.Objects[name]; ok {
			continue
		}
		if _, ok := tc.globalEnv.Types[name]; !ok {
			t.Fatalf("global %q has no type or value in global environment", name)
		}
	}

	for _, name := range []string{"String", "Number", "Error", "Window", "Document"} {
		sym, ok := tc.symbolTable.Global.Symbols[name]
		if !ok || sym.Type != symbols.InterfaceSymbol {
			t.Fatalf("interface %q was not registered: %#v", name, sym)
		}
		if !sym.FromDTS {
			t.Fatalf("interface %q was not marked as declaration-file symbol", name)
		}
	}

	stringSym := tc.symbolTable.Global.Symbols["String"]
	stringDecl, ok := stringSym.Node.(*ast.InterfaceDeclaration)
	if !ok {
		t.Fatalf("String node has type %T", stringSym.Node)
	}
	assertInterfaceMembers(t, stringDecl, "length", "charAt", "toUpperCase", "slice")

	windowSym := tc.symbolTable.Global.Symbols["Window"]
	windowDecl, ok := windowSym.Node.(*ast.InterfaceDeclaration)
	if !ok {
		t.Fatalf("Window node has type %T", windowSym.Node)
	}
	assertInterfaceMembers(t, windowDecl, "document", "alert", "requestAnimationFrame")

	documentSym := tc.symbolTable.Global.Symbols["Document"]
	documentDecl, ok := documentSym.Node.(*ast.InterfaceDeclaration)
	if !ok {
		t.Fatalf("Document node has type %T", documentSym.Node)
	}
	assertInterfaceMembers(t, documentDecl, "createElement", "querySelector")
}

func TestCheckFileUsesRealTypeScriptLibGlobalsAndMembers(t *testing.T) {
	root := t.TempDir()
	libDir := filepath.Join(root, "node_modules", "typescript", "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}

	libES5 := `
interface String { charAt(pos: number): string; }
declare var String: StringConstructor;
interface StringConstructor { (value?: any): string; }
interface Number { toFixed(fractionDigits?: number): string; }
declare var Number: NumberConstructor;
interface NumberConstructor { (value?: any): number; }
interface Error { message: string; }
declare var Error: ErrorConstructor;
interface ErrorConstructor { new (message?: string): Error; }
`
	libDOM := `
interface Window { alert(message?: any): void; }
interface Document { createElement(tagName: string): HTMLElement; }
interface HTMLElement {}
declare var window: Window;
declare var document: Document;
`
	if err := os.WriteFile(filepath.Join(libDir, "lib.es5.d.ts"), []byte(libES5), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "lib.dom.d.ts"), []byte(libDOM), 0o644); err != nil {
		t.Fatal(err)
	}

	tc := NewWithModuleResolver(root)
	tc.SetLibs([]string{"lib.es5.d.ts", "lib.dom.d.ts"})

	source := `
String(1);
Number("1");
const e = new Error("boom");
e.message;
const w: Window = window;
w.alert("hello");
window.alert("hello");
document.createElement("div");
`
	file, err := parser.ParseCode(source, "test.ts")
	if err != nil {
		t.Fatalf("parse test source: %v", err)
	}
	errs := tc.CheckFile("test.ts", file)
	for _, checkErr := range errs {
		if checkErr.Code == "TS2304" || checkErr.Code == "TS2339" {
			message := checkErr.Message
			for _, known := range []string{"String", "Number", "Error", "window", "document", "message", "alert", "createElement"} {
				if strings.Contains(message, known) {
					t.Fatalf("real TypeScript lib symbol/member %q rejected: %s", known, checkErr.Error())
				}
			}
		}
	}
}

func TestLoadRealTypeScriptLibsIsPermissiveForUnsupportedSyntax(t *testing.T) {
	root := t.TempDir()
	libDir := filepath.Join(root, "node_modules", "typescript", "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}

	content := `
interface Broken extends Foo<{ a: string }> {
    readonly name: string;
    method<T extends [string, string?]>(value: T): conditional<T>;
    "quoted-name"?: string;
    get value(): string;
}
declare function weird<T>(value: [string, string?]): T extends string ? string : number;
this is not valid TypeScript at all ???
`
	if err := os.WriteFile(filepath.Join(libDir, "lib.es5.d.ts"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	tc := NewWithModuleResolver(root)
	// A malformed unrelated declaration must not panic or prevent known real
	// declarations loaded before/after it from being registered.
	if got := tc.loadRealTypeScriptLibs([]string{"lib.es5.d.ts"}); got < 1 {
		t.Fatalf("lib was not loaded: %d", got)
	}
	sym, ok := tc.symbolTable.Global.Symbols["Broken"]
	if !ok {
		t.Fatal("Broken interface was not registered")
	}
	decl := sym.Node.(*ast.InterfaceDeclaration)
	assertInterfaceMembers(t, decl, "name", "method", "quoted-name", "value")
	if _, ok := tc.symbolTable.Global.Symbols["weird"]; !ok {
		t.Fatal("declare function after unsupported syntax was not registered")
	}
}

func assertInterfaceMembers(t *testing.T, decl *ast.InterfaceDeclaration, names ...string) {
	t.Helper()
	present := make(map[string]bool)
	for _, member := range decl.Members {
		if prop, ok := member.(ast.InterfaceProperty); ok && prop.Key != nil {
			present[prop.Key.Name] = true
		}
	}
	for _, name := range names {
		if !present[name] {
			t.Fatalf("member %q missing from %s; got %#v", name, decl.ID.Name, present)
		}
	}
}
