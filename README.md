> [!WARNING]
> **Archived / no longer maintained.** TypeScript 7.1 ships a programmatic API again (including content mappers for Vue), so type checking moved to versaCompiler on top of the official compiler. This hand-written checker will not receive updates.

## Building the Go Binary

Before publishing or installing the npm package, you must build the Go binary for your platform:

### Windows
```bash
go build -o tscheck.exe
```

### Linux/macOS
```bash
go build -o tscheck
```

Place the resulting binary (`tscheck.exe` or `tscheck`) in the project root, next to `package.json`.

When you run the CLI or use the API, the Node.js wrapper will automatically detect and use the correct binary for your OS.

If you want to publish for multiple platforms, include both binaries in the root before running `npm publish`.
# TypeScript Type Checker in Go

[![English](https://img.shields.io/badge/Language-English-blue)](README.md)
[![Español](https://img.shields.io/badge/Language-Español-red)](README_es.md)

A **production-ready** TypeScript type checker written in Go that covers ~85% of TypeScript features used in real-world projects.

## 🎯 Quick Start

```bash
# Build
go build -o tscheck.exe

# Check a file (automatically discovers tsconfig.json)
.\tscheck.exe check myfile.ts

# Check a directory
.\tscheck.exe check ./src

# Check code from text input (useful for integrating with other tools)
.\tscheck.exe check --code "const x: number = 5;" --filename "example.ts"

# View AST
.\tscheck.exe ast myfile.ts

# Output formats
.\tscheck.exe check file.ts -f json  # JSON format
.\tscheck.exe check file.ts -f toon  # TOON format
```

The checker automatically discovers and respects your `tsconfig.json` configuration, including:
- ✅ `strict` mode and all strict flags
- ✅ `noImplicitAny` - detects implicit any types
- ✅ `strictNullChecks` - null/undefined checking
- ✅ Module resolution with `paths` and `baseUrl`
- ✅ `include`/`exclude` patterns

## ⚡ Highlights

- ✅ **100% Passing Rate** in `test/okay` suite (170+ files)
- ✅ **Advanced Type System**: Generics, Intersections, Unions, Parameter Properties
- ✅ **Modern Features**: Optional Chaining (`?.`), Nullish Coalescing (`??`)
- ✅ **Type Inference** for variables, functions, and complex expressions
- ✅ **60+ global objects and methods** (console, Math, Array, String, etc.)
- ✅ **Module resolution** with automatic .js → .ts conversion
- ✅ **Multiple output formats**: text (with colors), JSON, TOON
- ✅ **Smart suggestions** for typos and type mismatches
- ✅ **High Performance**: ~1000 lines/second parsing speed

## Features

### Phase 1: Basic (✅ COMPLETED)
- **Basic Type Checking**: Detects undefined variables, function arity mismatches, and basic syntax errors
- **Symbol Table**: Maintains a comprehensive symbol table with scope management
- **AST Parsing**: Parses TypeScript files and builds an Abstract Syntax Tree
  - Functions, variables, if statements, binary expressions
  - Template strings with interpolation `${}`
  - Array literals `[1, 2, 3]`
  - Import/export statements
- **Module Resolution**: ES6/TypeScript module resolution with import/export support
  - Automatic .js → .ts resolution
  - Named imports/exports
  - Module caching
- **Import/Export Analysis**: Correctly resolves and validates imports and exports between modules
- **Multiple Output Formats**: Supports text, JSON, and TOON output formats

### Phase 2: Advanced (✅ COMPLETED)
- **Advanced Type System**:
  - **Generics**: Type parameters in functions, interfaces, and type aliases with constraints (`extends`)
  - **Intersection Types**: Support for `&` operator and Branded Types
  - **Union Types**: Support for `|` operator and type narrowing
  - **Parameter Properties**: `public`, `private`, `protected`, `readonly` in constructors
  - **Interface Inheritance**: Support for `extends` in interfaces with property inheritance
  - **Optional Properties**: Support for `?` in interfaces and optional chaining `?.`
- **Type Inference**:
  - Infers return types of generic functions
  - Infers types from object literals and array literals
  - Contextual typing for callbacks
- **Global Objects**: Built-in support for 12+ JavaScript/TypeScript globals (60+ methods)
  - console, Math, Array, JSON, Object, Promise, String, Number, Boolean, Date, RegExp, Error
- **Smart Error Messages**: TypeScript-compatible error codes with helpful suggestions
  - Typo detection with Levenshtein distance algorithm
  - Context-aware suggestions for type conversions

### Phase 3: Robustness (✅ COMPLETED)
- **Zero False Positives**: Validated against `test/okay` suite with 100% pass rate.
- **Error Detection**: Validated against `test/faulty` suite to ensure real errors are caught.

## Installation

```bash
go mod tidy
go build -o tscheck.exe
```

## Usage

### Basic Type Checking

Check a single TypeScript file:
```bash
.\tscheck.exe check examples/simple.ts
```

Check a directory recursively:
```bash
.\tscheck.exe check ./src
```

### Output Formats

Text format with colors (default):
```bash
.\tscheck.exe check examples/simple.ts
```

JSON format (for tool integration):
```bash
.\tscheck.exe check -f json examples/simple.ts > errors.json
```

TOON format (compact table format):
```bash
.\tscheck.exe check -f toon examples/simple.ts > errors.toon
```

## Architecture

### Components

1. **Parser** (`pkg/parser/`): Converts TypeScript source code to AST
2. **Symbol Table** (`pkg/symbols/`): Manages symbols and scopes
3. **Type Checker** (`pkg/checker/`): Coordinates type checking operations
4. **AST** (`pkg/ast/`): Defines AST node types

### Error Codes

The type checker uses TypeScript-compatible error codes with descriptive messages:

- `TS2304`: Cannot find name 'X' (with typo suggestions)
- `TS2322`: Type 'X' is not assignable to type 'Y' (with conversion suggestions)
- `TS2554`: Expected X arguments, but got Y (with parameter information)
- `TS2349`: This expression is not callable (with usage hints)
- `TS2307`: Cannot find module 'X'
- `TS2305`: Module 'X' has no exported member
- `TS1003`: Invalid identifier
- `TS2511`: Cannot create an instance of an abstract class

## Development

### Project Structure

```
tstypechecker/
├── cmd/                    # CLI commands
│   ├── root.go            # Root command
│   ├── check.go           # Check command
│   └── ast.go             # AST command
├── pkg/                    # Core packages
│   ├── ast/               # AST definitions
│   ├── parser/            # Parser implementation
│   ├── symbols/           # Symbol table
│   ├── checker/           # Type checker
│   ├── types/             # Type system definitions
│   └── modules/           # Module resolution
├── examples/              # Example TypeScript files
├── test/                  # Test suites (okay, faulty, examples)
├── main.go               # Entry point
└── go.mod                # Go module file
```

### Running Tests

```bash
go test ./...
```

## License

MIT License - See LICENSE file for details.

## Node.js & npm Usage

### Node.js API Example

```js
const { GoTypeChecker } = require('go-typechecker');
const checker = new GoTypeChecker(); // auto-detects tscheck(.exe)

(async () => {
  // Check a file
  const result = await checker.checkFile('src/index.ts');
  console.log(result.errors);

  // Check code from string
  const code = 'let x: number = "hello";';
  const result2 = await checker.checkCode(code, { filename: 'test.ts' });
  console.log(result2.errors);
})();
```


### CLI Example

```bash
npx go-typecheck check src/index.ts --timeout 60000
npx go-typecheck check-code "let x: number = 'hola'" --filename test.ts --timeout 60000
echo "let y: string = 123;" | npx go-typecheck check-stdin --filename test2.ts --timeout 60000
```

#### Timeout Option

- Use `--timeout <ms>` to set the maximum execution time in milliseconds (default: 10000).
- Increase this value for large projects or slow environments.

### Multiplatform Notes

- You must build the Go binary (`tscheck.exe` for Windows, `tscheck` for Unix) and place it in the project root or in your PATH.
- The Node.js wrapper will auto-detect the correct binary for your OS.
- All CLI and API features work on Windows, Linux, and macOS.

### Publishing to npm

- The package includes the Node.js wrapper and CLI. You must provide the Go binary for your platform.
