package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadTSConfigAcceptsCommentsAndTrailingCommas(t *testing.T) {
	dir := t.TempDir()
	content := `{
  // Line comment, including a URL: https://example.com
  "compilerOptions": {
    "strict": true, // trailing comment
    "lib": [
      "ES2022",
      "DOM", /* block comment */
      "DOM.Iterable",
    ],
    /* A string containing comment markers must remain untouched. */
    "jsxImportSource": "https://example.com//not-a-comment",
  },
  "include": ["src/**/*",],
  "exclude": ["node_modules",], // final comma
}`
	if err := os.WriteFile(filepath.Join(dir, "tsconfig.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	config, err := LoadTSConfig(dir)
	if err != nil {
		t.Fatalf("load JSONC tsconfig: %v", err)
	}
	if !config.CompilerOptions.Strict {
		t.Fatal("strict was not loaded")
	}
	if got := len(config.CompilerOptions.Lib); got != 3 {
		t.Fatalf("lib entries = %d, want 3: %#v", got, config.CompilerOptions.Lib)
	}
	if got := config.CompilerOptions.JSXImportSource; got != "https://example.com//not-a-comment" {
		t.Fatalf("string containing comment markers changed: %q", got)
	}
}

func TestStripJSONCPreservesEscapedQuotesAndCommentMarkersInStrings(t *testing.T) {
	valid := []byte("{\n\"a\": \"quote: \\\" // /* still string\",\n\"b\": \"\\\\\", /*x*/\n}")
	stripped := string(stripJSONC(valid))
	if !strings.Contains(stripped, `quote: \" // /* still string`) {
		t.Fatalf("string content changed: %s", stripped)
	}
	if !strings.Contains(stripped, `"\\"`) {
		t.Fatalf("escaped backslash changed: %s", stripped)
	}
}
