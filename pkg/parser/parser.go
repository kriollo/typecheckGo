package parser

import (
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"tstypechecker/pkg/ast"
)

// ParseFile parses a TypeScript file and returns our AST representation
func ParseFile(filename string) (file *ast.File, err error) {
	// A parser error in one source file must not abort an entire project check.
	defer func() {
		if recovered := recover(); recovered != nil {
			file = nil
			err = fmt.Errorf("parser panic in %s: %v", filename, recovered)
		}
	}()

	// Read file content
	content, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", filename, err)
	}

	// For now, we'll use a simple recursive descent parser
	// In a real implementation, you would integrate with oxc or swc parser
	file, err = parseTypeScript(string(content), filename)
	return file, err
}

// ParseCode parses TypeScript code from a string and returns our AST representation
func ParseCode(code, filename string) (file *ast.File, err error) {
	// Parse the code directly without reading from file
	defer func() {
		if recovered := recover(); recovered != nil {
			file = nil
			err = fmt.Errorf("parser panic in %s: %v", filename, recovered)
		}
	}()

	file, err = parseTypeScript(code, filename)
	return file, err
}

// Simple TypeScript parser implementation
func parseTypeScript(source, filename string) (*ast.File, error) {
	p := &parser{
		source:          source,
		filename:        filename,
		pos:             0,
		line:            1,
		column:          1,
		compilerOptions: make(map[string]string),
		virtualFiles:    make(map[string]string),
	}

	// Pre-process compiler directives
	p.extractCompilerDirectives()

	// Debug: print processed source if DEBUG_PARSER is enabled
	if debugParserEnabled {
		fmt.Printf("=== Source after directive extraction ===\n%s\n=== End source ===\n", p.source)
	}

	return p.parseFile()
}

const (
	// Límites de seguridad para prevenir loops infinitos
	maxParserIterations = 100000
	maxNestedDepth      = 1000
)

// Cache DEBUG_PARSER environment variable to avoid expensive os.Getenv calls
// This was consuming 84% of CPU time according to profiling
var debugParserEnabled = os.Getenv("DEBUG_PARSER") == "1"

type parser struct {
	source          string
	filename        string
	pos             int
	line            int
	column          int
	compilerOptions map[string]string // Para almacenar directivas como @allowJs, @checkJs, etc.
	virtualFiles    map[string]string // Para almacenar archivos virtuales definidos con @filename
}

func (p *parser) parseFile() (*ast.File, error) {
	startPos := p.currentPos()

	var statements []ast.Statement

	p.skipWhitespaceAndComments()

	lastPos := p.pos
	stuckCount := 0

	for !p.isAtEnd() {
		// DEBUGGING: Detect infinite loops
		if p.pos == lastPos {
			stuckCount++
			if stuckCount > 3 {
				return nil, fmt.Errorf("parser stuck at line %d, col %d, char: '%c' (pos %d)", p.line, p.column, p.source[p.pos], p.pos)
			}
		} else {
			stuckCount = 0
		}
		lastPos = p.pos

		stmt, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		if stmt != nil {
			statements = append(statements, stmt)
		}
		p.skipWhitespaceAndComments()
	}

	endPos := p.currentPos()

	return &ast.File{
		Name:     p.filename,
		Source:   p.source,
		Body:     statements,
		Position: startPos,
		EndPos:   endPos,
	}, nil
}

// ParserState captures the full state of the parser at a specific point
type ParserState struct {
	Pos    int
	Line   int
	Column int
}

func (p *parser) saveState() ParserState {
	return ParserState{
		Pos:    p.pos,
		Line:   p.line,
		Column: p.column,
	}
}

func (p *parser) restoreState(state ParserState) {
	p.pos = state.Pos
	p.line = state.Line
	p.column = state.Column
}

func (p *parser) parseStatement() (ast.Statement, error) {
	p.skipWhitespaceAndComments()

	if p.isAtEnd() {
		return nil, nil
	}

	// Prevent infinite loops by tracking position
	currentPos := p.pos

	// Empty statement
	if p.match(";") {
		p.advance()
		return &ast.EmptyStatement{
			Position: p.currentPos(),
			EndPos:   p.currentPos(),
		}, nil
	}

	// Handle async function declarations
	if p.matchKeyword("async") {
		state := p.saveState()
		p.advanceWord()
		p.skipWhitespaceAndComments()

		if p.matchKeyword("function") {
			funcDecl, err := p.parseFunctionDeclarationInternal()
			if err != nil {
				return nil, err
			}
			funcDecl.Async = true
			return funcDecl, nil
		}

		// Not an async function, restore state
		p.restoreState(state)
	}

	if p.matchKeyword("function") {
		return p.parseFunctionDeclaration()
	}

	if p.matchKeyword("var", "let", "const") {
		return p.parseVariableDeclaration()
	}

	if p.matchKeyword("return") {
		return p.parseReturnStatement()
	}

	if p.matchKeyword("if") {
		return p.parseIfStatement()
	}

	if p.matchKeyword("for") {
		return p.parseForStatement()
	}

	if p.matchKeyword("while") {
		return p.parseWhileStatement()
	}

	if p.matchKeyword("switch") {
		return p.parseSwitchStatement()
	}

	if p.matchKeyword("try") {
		return p.parseTryStatement()
	}

	if p.matchKeyword("throw") {
		return p.parseThrowStatement()
	}

	if p.matchKeyword("break") {
		return p.parseBreakStatement()
	}

	if p.matchKeyword("continue") {
		return p.parseContinueStatement()
	}

	if p.matchKeyword("import") {
		// `import(...)` is a dynamic import expression, not a static import
		// declaration. Fall through to expression-statement parsing.
		saved := p.saveState()
		p.advanceWord()
		p.skipWhitespaceAndComments()
		dynamicImport := p.match("(")
		p.restoreState(saved)
		if !dynamicImport {
			return p.parseImportDeclaration()
		}
	}

	if p.matchKeyword("export") {
		return p.parseExportDeclaration()
	}

	// Declare keyword (for .d.ts files)
	if p.matchKeyword("declare") {
		return p.parseDeclareStatement()
	}

	// Type declarations
	if p.matchKeyword("type") {
		return p.parseTypeAliasDeclaration()
	}

	if p.matchKeyword("interface") {
		return p.parseInterfaceDeclaration()
	}

	// Abstract class declaration
	if p.matchKeyword("abstract") {
		// Check if it's an abstract class
		savedPos := p.saveState()
		p.advanceWord()
		p.skipWhitespaceAndComments()

		if p.matchKeyword("class") {
			return p.parseClassDeclaration(true)
		}

		// If not a class, restore state (might be used elsewhere or invalid)
		p.restoreState(savedPos)
	}

	// Class declaration
	if p.matchKeyword("class") {
		return p.parseClassDeclaration(false)
	}

	// Enum declaration
	if p.matchKeyword("enum") {
		return p.parseEnumDeclaration()
	}

	// Namespace declaration
	if p.matchKeyword("namespace") {
		return p.parseNamespaceDeclaration()
	}

	// Handle block statements
	if p.match("{") {
		return p.parseBlockStatement()
	}

	// Try expression statement
	expr, err := p.parseExpression()
	if err != nil {
		return nil, err
	}

	if expr != nil {
		// Optional semicolon for expression statements
		p.skipWhitespaceAndComments()
		if p.match(";") {
			p.advance()
		}
		return &ast.ExpressionStatement{
			Expression: expr,
			Position:   expr.Pos(),
			EndPos:     p.currentPos(),
		}, nil
	}

	// CRITICAL: Prevent infinite loop - if we haven't advanced, skip one character
	if p.pos == currentPos {
		p.advance()
		return nil, fmt.Errorf("unexpected token at %s, skipping character '%c'", p.currentPos(), p.source[p.pos-1])
	}

	return nil, fmt.Errorf("unexpected token at %s", p.currentPos())
}

func (p *parser) parseFunctionDeclaration() (*ast.FunctionDeclaration, error) {
	return p.parseFunctionDeclarationInternal()
}

func (p *parser) parseFunctionDeclarationInternal() (*ast.FunctionDeclaration, error) {
	startPos := p.currentPos()

	p.consumeKeyword("function")
	p.skipWhitespaceAndComments()

	isGenerator := false
	if p.match("*") {
		p.advance()
		p.skipWhitespaceAndComments()
		isGenerator = true
	}

	name, err := p.parseIdentifier()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	// Handle generic type parameters: function name<T, U>(...)
	var typeParams []ast.TypeNode
	if p.match("<") {
		var err error
		typeParams, err = p.parseTypeParameters()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	p.expect("(")

	params, err := p.parseParameterList()
	if err != nil {
		return nil, err
	}

	p.expect(")")
	p.skipWhitespaceAndComments()

	// Handle return type annotation (: Type)
	var returnType ast.TypeNode
	if p.match(":") {
		p.advance() // consume ':'
		p.skipWhitespaceAndComments()

		// Parse return type properly using safe helper
		var err error
		returnType, err = p.parseReturnTypeAnnotation()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	var body *ast.BlockStatement

	// Check if we have a body or just a semicolon (overload signature)
	if p.match(";") {
		p.advance() // consume ';'
		body = nil
	} else {
		body, err = p.parseBlockStatement()
		if err != nil {
			return nil, err
		}
	}

	return &ast.FunctionDeclaration{
		ID:             name,
		Params:         params,
		ReturnType:     returnType,
		Body:           body,
		Async:          false,
		Generator:      isGenerator,
		TypeParameters: typeParams,
		Position:       startPos,
		EndPos:         p.currentPos(),
	}, nil
}

// parseFunctionExpression parses a function expression: function() {} or function name() {}
func (p *parser) parseFunctionExpression() (*ast.FunctionExpression, error) {
	startPos := p.currentPos()

	p.consumeKeyword("function")
	p.skipWhitespaceAndComments()

	// Name is optional for function expressions
	var name *ast.Identifier
	if p.matchIdentifier() {
		var err error
		name, err = p.parseIdentifier()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	p.expect("(")

	params, err := p.parseParameterList()
	if err != nil {
		return nil, err
	}

	p.expect(")")
	p.skipWhitespaceAndComments()

	// Handle return type annotation (: Type)
	var returnType ast.TypeNode
	if p.match(":") {
		p.advance() // consume ':'
		p.skipWhitespaceAndComments()

		// Parse return type properly using safe helper
		var err error
		returnType, err = p.parseReturnTypeAnnotation()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	body, err := p.parseBlockStatement()
	if err != nil {
		return nil, err
	}

	return &ast.FunctionExpression{
		ID:         name,
		Params:     params,
		ReturnType: returnType,
		Body:       body,
		Async:      false,
		Generator:  false,
		Position:   startPos,
		EndPos:     p.currentPos(),
	}, nil
}

// parseAsyncFunctionExpression parses an async function expression: async function() {} or async function name() {}
func (p *parser) parseAsyncFunctionExpression() (*ast.FunctionExpression, error) {
	startPos := p.currentPos()

	p.consumeKeyword("function")
	p.skipWhitespaceAndComments()

	// Name is optional for function expressions
	var name *ast.Identifier
	if p.matchIdentifier() {
		var err error
		name, err = p.parseIdentifier()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	p.expect("(")

	params, err := p.parseParameterList()
	if err != nil {
		return nil, err
	}

	p.expect(")")
	p.skipWhitespaceAndComments()

	// Handle return type annotation (: Type)
	var returnType ast.TypeNode
	if p.match(":") {
		p.advance() // consume ':'
		p.skipWhitespaceAndComments()

		// Parse return type properly using safe helper
		var err error
		returnType, err = p.parseReturnTypeAnnotation()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	body, err := p.parseBlockStatement()
	if err != nil {
		return nil, err
	}

	return &ast.FunctionExpression{
		ID:         name,
		Params:     params,
		ReturnType: returnType,
		Body:       body,
		Async:      true, // This is an async function
		Generator:  false,
		Position:   startPos,
		EndPos:     p.currentPos(),
	}, nil
}

func (p *parser) parseVariableDeclaration() (*ast.VariableDeclaration, error) {
	startPos := p.currentPos()

	kind := p.consumeKeyword("var", "let", "const")
	p.skipWhitespaceAndComments()

	var declarators []*ast.VariableDeclarator

	for {
		// Check for destructuring pattern
		if p.match("{") || p.match("[") {
			// Parse destructuring patterns and extract variable names
			patternStart := p.currentPos()
			openChar := p.source[p.pos]
			closeChar := byte('}')
			isObjectPattern := openChar == '{'
			if openChar == '[' {
				closeChar = ']'
			}

			p.advance() // consume opening { or [
			p.skipWhitespaceAndComments()

			// Extract variable names from the destructuring pattern
			var extractedNames []string
			depth := 1
			currentName := ""
			skippingDefault := false

			for depth > 0 && !p.isAtEnd() {
				ch := p.source[p.pos]

				if ch == openChar {
					depth++
					p.advance()
				} else if ch == closeChar {
					depth--
					if depth == 0 {
						// Add current name if exists
						if currentName != "" {
							extractedNames = append(extractedNames, strings.TrimSpace(currentName))
							currentName = ""
							skippingDefault = false
						}
					}
					p.advance()
				} else if ch == ',' && depth == 1 {
					// End of one binding
					if currentName != "" {
						extractedNames = append(extractedNames, strings.TrimSpace(currentName))
						currentName = ""
						skippingDefault = false
					}
					p.advance()
					p.skipWhitespaceAndComments()
				} else if ch == ':' && isObjectPattern && depth == 1 {
					// In object pattern, skip the rename part (e.g., {oldName: newName})
					// We want to capture 'newName', not 'oldName'
					currentName = ""
					skippingDefault = false
					p.advance()
					p.skipWhitespaceAndComments()
				} else if ch == '=' && depth == 1 {
					// Start of default value, stop capturing name
					skippingDefault = true
					p.advance()
				} else if !skippingDefault && ((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$' ||
					(currentName != "" && ch >= '0' && ch <= '9') || ch > 127) {
					currentName += string(ch)
					p.advance()
				} else if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
					p.skipWhitespaceAndComments()
				} else {
					// Other characters (like quotes in default values), skip
					p.advance()
				}
			}

			var typeAnnotation ast.TypeNode
			var init ast.Expression
			p.skipWhitespaceAndComments()

			// Parse type annotation if present (: Type)
			if p.match(":") {
				p.advance()
				p.skipWhitespaceAndComments()
				var err error
				typeAnnotation, err = p.parseTypeAnnotation()
				if err != nil {
					return nil, err
				}
				p.skipWhitespaceAndComments()
			}

			if p.match("=") {
				p.advance()
				p.skipWhitespaceAndComments()
				var err error
				init, err = p.parseExpression()
				if err != nil {
					return nil, err
				}
			}

			// Create a declarator for each extracted name
			if len(extractedNames) > 0 {
				for _, name := range extractedNames {
					if name != "" {
						id := &ast.Identifier{
							Name:     name,
							Position: patternStart,
							EndPos:   p.currentPos(),
						}
						declarators = append(declarators, &ast.VariableDeclarator{
							ID:             id,
							TypeAnnotation: typeAnnotation,
							Init:           init,
							Position:       id.Pos(),
							EndPos:         p.currentPos(),
						})
					}
				}
			} else {
				// Fallback: create placeholder if no names were extracted
				id := &ast.Identifier{
					Name:     "destructured_binding",
					Position: patternStart,
					EndPos:   p.currentPos(),
				}
				declarators = append(declarators, &ast.VariableDeclarator{
					ID:             id,
					TypeAnnotation: typeAnnotation,
					Init:           init,
					Position:       id.Pos(),
					EndPos:         p.currentPos(),
				})
			}

			p.skipWhitespaceAndComments()
			if !p.match(",") {
				break
			}
			p.advance()
			p.skipWhitespaceAndComments()
			continue
		}

		// Regular identifier pattern
		id, err := p.parseIdentifier()
		if err != nil {
			return nil, err
		}

		var typeAnnotation ast.TypeNode
		var init ast.Expression
		p.skipWhitespaceAndComments()

		// Parse type annotation if present (: Type)
		if p.match(":") {
			p.advance()
			p.skipWhitespaceAndComments()
			typeAnnotation, err = p.parseTypeAnnotation()
			if err != nil {
				return nil, err
			}
			p.skipWhitespaceAndComments()
		}

		if p.match("=") {
			p.advance()
			p.skipWhitespaceAndComments()
			init, err = p.parseExpression()
			if err != nil {
				return nil, err
			}
		}

		declarators = append(declarators, &ast.VariableDeclarator{
			ID:             id,
			TypeAnnotation: typeAnnotation,
			Init:           init,
			Position:       id.Pos(),
			EndPos:         p.currentPos(),
		})

		p.skipWhitespaceAndComments()
		if !p.match(",") {
			break
		}
		p.advance()
		p.skipWhitespaceAndComments()
	}

	// Optional semicolon
	p.skipWhitespaceAndComments()
	if p.match(";") {
		p.advance()
	}

	return &ast.VariableDeclaration{
		Kind:     kind,
		Decls:    declarators,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseReturnStatement() (*ast.ReturnStatement, error) {
	startPos := p.currentPos()

	p.consumeKeyword("return")
	p.skipWhitespaceAndComments()

	var arg ast.Expression
	if !p.isAtEnd() && !p.match(";") && !p.match("}") {
		var err error
		arg, err = p.parseExpression()
		if err != nil {
			return nil, err
		}
	}

	// Optional semicolon
	p.skipWhitespaceAndComments()
	if p.match(";") {
		p.advance()
	}

	return &ast.ReturnStatement{
		Argument: arg,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseIfStatement() (*ast.IfStatement, error) {
	startPos := p.currentPos()

	p.consumeKeyword("if")
	p.skipWhitespaceAndComments()

	p.expect("(")
	p.skipWhitespaceAndComments()

	// Parse the condition
	test, err := p.parseExpression()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()
	p.expect(")")
	p.skipWhitespaceAndComments()

	// Parse the consequent (then branch)
	consequent, err := p.parseStatement()
	if err != nil {
		return nil, err
	}

	if consequent == nil {
		return nil, fmt.Errorf("expected statement after 'if' condition")
	}

	p.skipWhitespaceAndComments()

	// Parse the alternate (else branch), if present
	var alternate ast.Statement
	if p.matchKeyword("else") {
		p.consumeKeyword("else") // consume 'else' keyword
		p.skipWhitespaceAndComments()

		alternate, err = p.parseStatement()
		if err != nil {
			return nil, err
		}

		if alternate == nil {
			return nil, fmt.Errorf("expected statement after 'else'")
		}
	}

	return &ast.IfStatement{
		Test:       test,
		Consequent: consequent,
		Alternate:  alternate,
		Position:   startPos,
		EndPos:     p.currentPos(),
	}, nil
}

func (p *parser) parseForStatement() (*ast.ForStatement, error) {
	startPos := p.currentPos()

	p.consumeKeyword("for")
	p.skipWhitespaceAndComments()

	p.expect("(")
	p.skipWhitespaceAndComments()

	// Simple approach: Skip the entire for header for for-in/for-of loops
	// Look ahead to see if we have a for-in or for-of loop
	headerStart := p.pos

	// Skip until we find ) to check if there's 'in' or 'of'
	hasInOrOf := false
	depth := 0
	iterations := 0
	for !p.isAtEnd() && (depth > 0 || !p.match(")")) && iterations < maxParserIterations {
		iterations++
		if p.match("(") {
			depth++
		} else if p.match(")") && depth > 0 {
			depth--
		}

		// Check for 'in' or 'of' keywords (not inside nested parens)
		if depth == 0 && (p.matchKeyword("in") || p.matchKeyword("of")) {
			hasInOrOf = true
		}

		p.advance()

		if depth == 0 && p.match(")") {
			break
		}
	}

	// Restore position
	p.pos = headerStart

	if hasInOrOf {
		// Parse for-in/for-of loop properly
		// Example: for (const item of items) { ... }
		// We need to parse the variable declaration

		var init ast.Node

		// Check for variable declaration (const, let, var)
		if p.matchKeyword("const", "let", "var") {
			varDecl, err := p.parseVariableDeclaration()
			if err != nil {
				return nil, err
			}
			init = varDecl
		} else {
			// Parse identifier or pattern (for cases like: for (item of items))
			expr, err := p.parseExpression()
			if err != nil {
				return nil, err
			}
			init = &ast.ExpressionStatement{Expression: expr}
		}

		p.skipWhitespaceAndComments()

		// Skip 'in' or 'of' keyword
		if p.matchKeyword("in") || p.matchKeyword("of") {
			p.advanceWord()
		}

		p.skipWhitespaceAndComments()

		// Skip the iterable expression until )
		depth = 0
		maxIterations := 1000
		iterations := 0
		for !p.isAtEnd() && (depth > 0 || !p.match(")")) && iterations < maxIterations {
			iterations++
			if p.match("(") {
				depth++
			} else if p.match(")") && depth > 0 {
				depth--
			}
			p.advance()
			if depth == 0 && p.match(")") {
				break
			}
		}

		if iterations >= maxIterations {
			return nil, fmt.Errorf("infinite loop detected in for-in/for-of header")
		}

		if !p.match(")") {
			return nil, fmt.Errorf("expected ')' in for-in/for-of loop")
		}
		p.advance()
		p.skipWhitespaceAndComments()

		// Parse body
		body, err := p.parseStatement()
		if err != nil {
			return nil, err
		}

		// Return with init so the binder can register the variable
		return &ast.ForStatement{
			Init:     init,
			Test:     nil,
			Update:   nil,
			Body:     body,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Regular for loop
	// Parse init (can be variable declaration or expression)
	var init ast.Node
	if p.matchKeyword("var", "let", "const") {
		varDecl, err := p.parseVariableDeclaration()
		if err != nil {
			return nil, err
		}
		init = varDecl
	} else if !p.match(";") {
		expr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		init = &ast.ExpressionStatement{Expression: expr}
		p.skipWhitespaceAndComments()
		if p.match(";") {
			p.advance()
		}
	} else {
		p.advance() // consume ;
	}

	p.skipWhitespaceAndComments()

	// Parse test
	var test ast.Expression
	if !p.match(";") {
		var err error
		test, err = p.parseExpression()
		if err != nil {
			return nil, err
		}
	}

	p.skipWhitespaceAndComments()
	if p.match(";") {
		p.advance()
	}
	p.skipWhitespaceAndComments()

	// Parse update
	var update ast.Expression
	if !p.match(")") {
		var err error
		update, err = p.parseExpression()
		if err != nil {
			return nil, err
		}
	}

	p.skipWhitespaceAndComments()
	p.expect(")")
	p.skipWhitespaceAndComments()

	// Parse body
	body, err := p.parseStatement()
	if err != nil {
		return nil, err
	}

	return &ast.ForStatement{
		Init:     init,
		Test:     test,
		Update:   update,
		Body:     body,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseWhileStatement() (*ast.WhileStatement, error) {
	startPos := p.currentPos()

	p.consumeKeyword("while")
	p.skipWhitespaceAndComments()

	p.expect("(")
	p.skipWhitespaceAndComments()

	// Parse test
	test, err := p.parseExpression()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()
	p.expect(")")
	p.skipWhitespaceAndComments()

	// Parse body
	body, err := p.parseStatement()
	if err != nil {
		return nil, err
	}

	return &ast.WhileStatement{
		Test:     test,
		Body:     body,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseSwitchStatement() (*ast.SwitchStatement, error) {
	startPos := p.currentPos()

	p.consumeKeyword("switch")
	p.skipWhitespaceAndComments()

	p.expect("(")
	p.skipWhitespaceAndComments()

	discriminant, err := p.parseExpression()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()
	p.expect(")")
	p.skipWhitespaceAndComments()

	p.expect("{")
	p.skipWhitespaceAndComments()

	var cases []*ast.SwitchCase

	for !p.match("}") && !p.isAtEnd() {
		caseStartPos := p.currentPos()
		var test ast.Expression

		if p.matchKeyword("case") {
			p.consumeKeyword("case")
			p.skipWhitespaceAndComments()
			test, err = p.parseExpression()
			if err != nil {
				return nil, err
			}
		} else if p.matchKeyword("default") {
			p.consumeKeyword("default")
			// test remains nil for default
		} else {
			return nil, fmt.Errorf("expected 'case' or 'default' in switch statement at %s", p.currentPos())
		}

		p.skipWhitespaceAndComments()
		p.expect(":")
		p.skipWhitespaceAndComments()

		var consequent []ast.Statement
		for !p.isAtEnd() && !p.match("case") && !p.match("default") && !p.match("}") {
			// Allow break statements
			if p.matchKeyword("break") {
				p.consumeKeyword("break")
				p.skipWhitespaceAndComments()
				if p.match(";") {
					p.advance()
				}
				p.skipWhitespaceAndComments()
				break // Exit statement loop for this case
			}

			stmt, err := p.parseStatement()
			if err != nil {
				return nil, err
			}
			if stmt != nil {
				consequent = append(consequent, stmt)
			}
			p.skipWhitespaceAndComments()
		}

		cases = append(cases, &ast.SwitchCase{
			Test:       test,
			Consequent: consequent,
			Position:   caseStartPos,
			EndPos:     p.currentPos(),
		})
	}

	p.expect("}")

	return &ast.SwitchStatement{
		Discriminant: discriminant,
		Cases:        cases,
		Position:     startPos,
		EndPos:       p.currentPos(),
	}, nil
}

func (p *parser) parseBlockStatement() (*ast.BlockStatement, error) {
	startPos := p.currentPos()

	p.expect("{")
	p.skipWhitespaceAndComments()

	var statements []ast.Statement

	iterations := 0
	for !p.match("}") && !p.isAtEnd() && iterations < maxParserIterations {
		iterations++
		stmt, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		if stmt != nil {
			statements = append(statements, stmt)
		}
		p.skipWhitespaceAndComments()
	}

	if p.isAtEnd() {
		return nil, fmt.Errorf("unexpected end of file, expected '}'")
	}

	p.expect("}")

	return &ast.BlockStatement{
		Body:     statements,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseExpression() (ast.Expression, error) {
	return p.parseAssignmentExpression()
}

func (p *parser) parseAssignmentExpression() (ast.Expression, error) {
	left, err := p.parseConditionalExpression()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	// Check for assignment operators
	var op string
	if p.match("+=") {
		op = "+="
	} else if p.match("-=") {
		op = "-="
	} else if p.match("*=") {
		op = "*="
	} else if p.match("/=") {
		op = "/="
	} else if p.match("??=") {
		op = "??="
	} else if p.match("||=") {
		op = "||="
	} else if p.match("&&=") {
		op = "&&="
	} else if p.match("=") && !p.match("==") && !p.match("===") {
		op = "="
	}

	if op != "" {
		startPos := left.Pos()
		p.advanceString(len(op))
		p.skipWhitespaceAndComments()

		right, err := p.parseAssignmentExpression()
		if err != nil {
			return nil, err
		}

		return &ast.AssignmentExpression{
			Left:     left,
			Operator: op,
			Right:    right,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	return left, nil
}

func (p *parser) parseConditionalExpression() (ast.Expression, error) {
	expr, err := p.parseBinaryExpression()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	// Check for satisfies operator
	if p.matchKeyword("satisfies") {
		startPos := expr.Pos()
		p.advanceWord() // consume 'satisfies'
		p.skipWhitespaceAndComments()

		typeAnn, err := p.parseTypeAnnotationFull()
		if err != nil {
			return nil, err
		}

		return &ast.SatisfiesExpression{
			Expression:     expr,
			TypeAnnotation: typeAnn,
			Position:       startPos,
			EndPos:         p.currentPos(),
		}, nil
	}

	// Check for ternary operator (but not optional chaining ?., nullish ??,
	// or logical assignment ??=).
	if p.match("?") && p.peek(1) != "." && p.peek(1) != "?" {
		p.advance()
		p.skipWhitespaceAndComments()

		consequent, err := p.parseAssignmentExpression()
		if err != nil {
			return nil, err
		}

		p.skipWhitespaceAndComments()
		p.expect(":")
		p.skipWhitespaceAndComments()

		alternate, err := p.parseAssignmentExpression()
		if err != nil {
			return nil, err
		}

		return &ast.ConditionalExpression{
			Test:       expr,
			Consequent: consequent,
			Alternate:  alternate,
			Position:   expr.Pos(),
			EndPos:     alternate.End(),
		}, nil
	}

	return expr, nil
}

func (p *parser) parseBinaryExpression() (ast.Expression, error) {
	left, err := p.parseUnaryExpression()
	if err != nil {
		return nil, err
	}

	if left == nil {
		return nil, nil
	}

	p.skipWhitespaceAndComments()

	// Handle binary operators (simple left-to-right parsing for now)
	iterations := 0
	for !p.isAtEnd() && iterations < maxParserIterations {
		iterations++
		var op string
		// Check multi-character operators first
		if p.match("===") {
			op = "==="
		} else if p.match("!==") {
			op = "!=="
		} else if p.match("**") {
			op = "**"
		} else if p.match("==") {
			op = "=="
		} else if p.match("!=") {
			op = "!="
		} else if p.match("<=") {
			op = "<="
		} else if p.match(">=") {
			op = ">="
		} else if p.match("&&") && p.peekString(3) != "&&=" {
			op = "&&"
		} else if p.match("||") && p.peekString(3) != "||=" {
			op = "||"
		} else if p.match("??") && p.peekString(3) != "??=" {
			op = "??"
		} else if p.matchKeyword("in") {
			op = "in"
		} else if p.matchKeyword("instanceof") {
			op = "instanceof"
		} else if p.matchKeyword("as") {
			startPos := left.Pos()
			p.advanceWord() // consume 'as'
			p.skipWhitespaceAndComments()

			typeNode, err := p.parseTypeAnnotationFull()
			if err != nil {
				return nil, err
			}

			left = &ast.AsExpression{
				Expression:     left,
				TypeAnnotation: typeNode,
				Position:       startPos,
				EndPos:         p.currentPos(),
			}
			continue
		} else if p.match("+") && p.peek(1) != "+" && p.peek(1) != "=" {
			op = "+"
		} else if p.match("-") && p.peek(1) != "-" && p.peek(1) != "=" {
			op = "-"
		} else if p.match("*") && p.peek(1) != "=" {
			op = "*"
		} else if p.match("/") && p.peek(1) != "=" {
			op = "/"
		} else if p.match("%") {
			op = "%"
		} else if p.match("<") && p.peek(1) != "=" {
			op = "<"
		} else if p.match(">") && p.peek(1) != "=" {
			op = ">"
		} else {
			break
		}

		if op != "" {
			startPos := left.Pos()
			p.advanceString(len(op))
			p.skipWhitespaceAndComments()

			// Parse the right operand (unary expression to handle typeof, !, etc.)
			right, err := p.parseUnaryExpression()
			if err != nil {
				return nil, err
			}

			if right == nil {
				return nil, fmt.Errorf("expected right operand for operator %s at %d:%d", op, p.line, p.column)
			}

			left = &ast.BinaryExpression{
				Left:     left,
				Operator: op,
				Right:    right,
				Position: startPos,
				EndPos:   p.currentPos(),
			}

			p.skipWhitespaceAndComments()
		} else {
			break
		}
	}

	return left, nil
}

func (p *parser) parseCallExpression() (ast.Expression, error) {
	left, err := p.parseMemberExpression()
	if err != nil {
		return nil, err
	}

	// Check for nil left expression
	if left == nil {
		// Return nil instead of error to allow caller to handle "no expression found"
		// This fixes "unexpected nil expression in call chain" when parsing invalid syntax like top-level unions
		return nil, nil
	}

	// Loop para manejar chains como: obj.method().prop.method2()
	iterations := 0
	for iterations < maxParserIterations {
		iterations++
		p.skipWhitespaceAndComments()

		// Check for generic type arguments before call expression: func<Type>(args)
		var typeArgs []ast.TypeNode
		if p.match("<") {
			// Try to parse as type arguments - if it fails, it might be a comparison
			savedPos := p.pos
			p.advance()
			p.skipWhitespaceAndComments()

			// Try parsing type arguments
			parseSuccess := true
			for {
				typeArg, err := p.parseTypeAnnotation()
				if err != nil {
					parseSuccess = false
					break
				}
				typeArgs = append(typeArgs, typeArg)

				p.skipWhitespaceAndComments()
				if p.match(",") {
					p.advance()
					p.skipWhitespaceAndComments()
				} else {
					break
				}
			}

			p.skipWhitespaceAndComments()
			if parseSuccess && p.match(">") {
				p.advance()
			} else {
				// Not type arguments, restore position
				p.pos = savedPos
				typeArgs = nil
			}
		}

		optionalCall := p.peekString(3) == "?.("
		if p.match("(") || optionalCall {
			// Call expression, including optional calls: fn?.(args)
			startPos := left.Pos()
			if optionalCall {
				p.advanceString(2) // consume '?.'
			}
			p.advance() // consume '('

			var args []ast.Expression

			argIterations := 0
			for !p.match(")") && !p.isAtEnd() && argIterations < maxParserIterations {
				argIterations++
				p.skipWhitespaceAndComments()
				if p.match("...") {
					startPos := p.currentPos()
					p.advanceString(3)
					p.skipWhitespaceAndComments()
					arg, err := p.parseExpression()
					if err != nil {
						return nil, err
					}
					args = append(args, &ast.SpreadElement{
						Argument: arg,
						Position: startPos,
						EndPos:   p.currentPos(),
					})
				} else {
					arg, err := p.parseExpression()
					if err != nil {
						return nil, err
					}
					if arg != nil {
						args = append(args, arg)
					}
				}

				p.skipWhitespaceAndComments()
				if p.match(",") {
					p.advance()
					p.skipWhitespaceAndComments()
					// Allow a trailing comma before ')'.
					if p.match(")") {
						break
					}
				}
			}

			p.expect(")")

			left = &ast.CallExpression{
				Callee:        left,
				TypeArguments: typeArgs,
				Arguments:     args,
				Optional:      optionalCall,
				Position:      startPos,
				EndPos:        p.currentPos(),
			}
			// Continuar el loop para parsear .prop o () siguiente
			continue
		}

		/*
			if p.peekString(3) == "?.(" {
				startPos := left.Pos()
				p.advanceString(2) // consume ?.
				p.skipWhitespaceAndComments()
				p.advance() // consume (

				var args []ast.Expression

				argIterations := 0
				for !p.match(")") && !p.isAtEnd() && argIterations < maxParserIterations {
					argIterations++
					p.skipWhitespaceAndComments()
					arg, err := p.parseExpression()
					if err != nil {
						return nil, err
					}
					args = append(args, arg)

					p.skipWhitespaceAndComments()
					if p.match(",") {
						p.advance()
						p.skipWhitespaceAndComments()
					}
				}

				p.expect(")")

				left = &ast.CallExpression{
					Callee:        left,
					TypeArguments: typeArgs,
					Arguments:     args,
					Optional:      true,
					Position:      startPos,
					EndPos:        p.currentPos(),
				}
				continue
			}
		*/

		// Check for tagged template literal: identifier`...`
		if p.match("`") {
			// Tagged template literal
			startPos := left.Pos()
			templateStr := p.advanceStringLiteral()

			// Create a template literal as the argument
			templateArg := &ast.Literal{
				Value:    templateStr[1 : len(templateStr)-1], // Remove backticks
				Raw:      templateStr,
				Position: p.currentPos(),
				EndPos:   p.currentPos(),
			}

			left = &ast.CallExpression{
				Callee:        left,
				TypeArguments: nil,
				Arguments:     []ast.Expression{templateArg},
				Position:      startPos,
				EndPos:        p.currentPos(),
			}
			// Continuar el loop
			continue
		}

		if p.match("!") && p.peekString(2) != "!=" && p.peekString(3) != "!==" {
			startPos := left.Pos()
			p.advance()
			left = &ast.NonNullExpression{Expression: left, Position: startPos, EndPos: p.currentPos()}
			continue
		}

		if p.peekString(3) == "?.[" {
			// Optional computed member after calls/members: obj.fn()?.[key]
			startPos := left.Pos()
			p.advanceString(2)
			p.skipWhitespaceAndComments()
			p.advance() // consume '['
			p.skipWhitespaceAndComments()

			prop, err := p.parseExpression()
			if err != nil {
				return nil, err
			}
			p.skipWhitespaceAndComments()
			if !p.match("]") {
				return nil, fmt.Errorf("expected ']' in computed member expression")
			}
			p.advance()

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: true,
				Optional: true,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
			continue
		}

		// Check for optional chaining ?. or regular .
		if p.match("?.") {
			if left == nil {
				return nil, fmt.Errorf("unexpected nil expression before optional chaining")
			}
			startPos := left.Pos()
			p.advanceString(2) // consume ?.
			p.skipWhitespaceAndComments()

			prop, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: false,
				Optional: true,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
			continue
		}

		if p.match(".") {
			if left == nil {
				return nil, fmt.Errorf("unexpected nil expression before member access")
			}
			startPos := left.Pos()
			p.advance()
			p.skipWhitespaceAndComments()

			prop, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: false,
				Optional: false,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
			continue
		}

		if p.match("[") {
			// Computed member expression
			if left == nil {
				return nil, fmt.Errorf("unexpected nil expression before computed property")
			}
			startPos := left.Pos()
			p.advance()
			p.skipWhitespaceAndComments()

			prop, err := p.parseExpression()
			if err != nil {
				return nil, err
			}

			p.skipWhitespaceAndComments()
			if !p.match("]") {
				return nil, fmt.Errorf("expected ']' in computed member expression")
			}
			p.advance()

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: true,
				Optional: false,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
			continue
		}

		// No más member/call expressions
		break
	}

	return left, nil
}

func (p *parser) parseMemberExpression() (ast.Expression, error) {
	left, err := p.parsePrimaryExpression()
	if err != nil {
		return nil, err
	}

	if left == nil {
		return nil, nil
	}

	// Handle chained member expressions (e.g., document.head.append)
	iterations := 0
	for iterations < maxParserIterations {
		iterations++
		p.skipWhitespaceAndComments()

		if p.match("!") && p.peekString(2) != "!=" && p.peekString(3) != "!==" {
			// TypeScript postfix non-null assertion, including a!.b and a!().
			startPos := left.Pos()
			p.advance()
			left = &ast.NonNullExpression{Expression: left, Position: startPos, EndPos: p.currentPos()}
			continue
		}

		// `fn?.(args)` is an optional call, not an optional property named
		// `(`. Let parseCallExpression handle it.
		if p.peekString(3) == "?.(" {
			break
		}

		if p.peekString(3) == "?.[" {
			// Optional computed member: obj?.[key]
			startPos := left.Pos()
			p.advanceString(2) // consume '?.'
			p.skipWhitespaceAndComments()
			p.advance() // consume '['
			p.skipWhitespaceAndComments()

			prop, err := p.parseExpression()
			if err != nil {
				return nil, err
			}

			p.skipWhitespaceAndComments()
			if !p.match("]") {
				return nil, fmt.Errorf("expected ']' in computed member expression")
			}
			p.advance()

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: true,
				Optional: true,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
			continue
		}

		// Check for optional chaining ?. or regular .
		isOptional := false
		if p.match("?.") {
			isOptional = true
			startPos := left.Pos()
			p.advanceString(2) // consume ?.
			p.skipWhitespaceAndComments()

			prop, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: false,
				Optional: isOptional,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
		} else if p.match(".") {
			startPos := left.Pos()
			p.advance()
			p.skipWhitespaceAndComments()

			prop, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: false,
				Optional: false,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
		} else if p.match("[") {
			// Handle computed member expressions (e.g., obj[prop])
			startPos := left.Pos()
			p.advance()
			p.skipWhitespaceAndComments()

			prop, err := p.parseExpression()
			if err != nil {
				return nil, err
			}

			p.skipWhitespaceAndComments()
			if !p.match("]") {
				return nil, fmt.Errorf("expected ']' in computed member expression")
			}
			p.advance()

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: true,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
		} else if p.match("?.") && p.peek(2) == "[" {
			// Handle optional computed member expressions (e.g., obj?.[prop])
			startPos := left.Pos()
			p.advanceString(2) // consume ?.
			p.skipWhitespaceAndComments()
			p.advance() // consume [
			p.skipWhitespaceAndComments()

			prop, err := p.parseExpression()
			if err != nil {
				return nil, err
			}

			p.skipWhitespaceAndComments()
			if !p.match("]") {
				return nil, fmt.Errorf("expected ']' in computed member expression")
			}
			p.advance()

			left = &ast.MemberExpression{
				Object:   left,
				Property: prop,
				Computed: true,
				Optional: true,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
		} else {
			break
		}
	}

	return left, nil
}

func (p *parser) parseUnaryExpression() (ast.Expression, error) {
	p.skipWhitespaceAndComments()

	// Check for unary operators (check multi-char first)
	var op string
	startPos := p.currentPos()

	// Check for keyword unary operators first
	if p.matchKeyword("await") {
		op = "await"
		p.advanceString(5)
	} else if p.matchKeyword("typeof") {
		op = "typeof"
		p.advanceString(6)
	} else if p.matchKeyword("void") {
		op = "void"
		p.advanceString(4)
	} else if p.matchKeyword("delete") {
		op = "delete"
		p.advanceString(6)
	} else if p.peekString(2) == "++" {
		op = "++"
		p.advanceString(2)
	} else if p.peekString(2) == "--" {
		op = "--"
		p.advanceString(2)
	} else if p.match("!") {
		op = "!"
		p.advance()
	} else if p.match("-") {
		// Unary minus
		op = "-"
		p.advance()
	} else if p.match("+") {
		// Unary plus
		op = "+"
		p.advance()
	}

	if op != "" {
		p.skipWhitespaceAndComments()
		argument, err := p.parseUnaryExpression()
		if err != nil {
			return nil, err
		}

		return &ast.UnaryExpression{
			Operator: op,
			Argument: argument,
			Prefix:   true,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Parse postfix expression (call, member, postfix ++)
	return p.parsePostfixExpression()
}

func (p *parser) parsePostfixExpression() (ast.Expression, error) {
	expr, err := p.parseCallExpression()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	// NOTE: 'as' type assertions are now handled in parseBinaryExpression
	// to ensure they are properly parsed as AsExpression nodes
	// The following code was skipping 'as' annotations instead of parsing them:
	/*
		// Check for type assertion: expr as Type (can be chained: expr as T1 as T2)
		iterations := 0
		for p.matchKeyword("as") && iterations < maxParserIterations {
			iterations++
			p.advanceWord()
			p.skipWhitespaceAndComments()
			// Skip the type annotation (can be union type: Type1 | Type2)
			p.skipTypeAnnotation()
			p.skipWhitespaceAndComments()
			// Continue to check for more 'as' keywords
		}
	*/

	// Check for postfix ++ or --
	if p.match("++") {
		p.advanceString(2)
		return &ast.UnaryExpression{
			Operator: "++",
			Argument: expr,
			Prefix:   false,
			Position: expr.Pos(),
			EndPos:   p.currentPos(),
		}, nil
	} else if p.match("--") {
		p.advanceString(2)
		return &ast.UnaryExpression{
			Operator: "--",
			Argument: expr,
			Prefix:   false,
			Position: expr.Pos(),
			EndPos:   p.currentPos(),
		}, nil
	}

	return expr, nil
}

func (p *parser) parsePrimaryExpression() (ast.Expression, error) {
	p.skipWhitespaceAndComments()

	// Check for async arrow function or async function expression
	if p.matchKeyword("async") {
		state := p.saveState()
		p.advanceWord()
		p.skipWhitespaceAndComments()

		// Check if followed by 'function' keyword for async function expression
		if p.matchKeyword("function") {
			// async function () {} or async function name() {}
			return p.parseAsyncFunctionExpression()
		}

		// Check if followed by ( for async (params) => or identifier for async x =>
		if p.match("(") || p.matchIdentifier() {
			// Look ahead to confirm it's an arrow function
			tempState := p.saveState()
			isAsyncArrow := false

			if p.match("(") {
				// async (params) => pattern
				p.advance()
				// Skip to matching )
				depth := 1
				for depth > 0 && !p.isAtEnd() {
					if p.match("(") {
						depth++
						p.advance()
					} else if p.match(")") {
						depth--
						p.advance()
						if depth == 0 {
							break
						}
					} else {
						p.advance()
					}
				}
				p.skipWhitespaceAndComments()
				// Check for : (return type annotation)
				if p.match(":") {
					p.advance()
					p.skipWhitespaceAndComments()
					p.skipTypeAnnotation()
					p.skipWhitespaceAndComments()
				}
				// Check for =>
				if p.match("=") && p.peek(1) == ">" {
					isAsyncArrow = true
				}
			} else if p.matchIdentifier() {
				// async identifier => pattern
				p.advanceWord()
				p.skipWhitespaceAndComments()
				if p.match("=") && p.peek(1) == ">" {
					isAsyncArrow = true
				}
			}

			if isAsyncArrow {
				// Reset and parse as arrow function
				p.restoreState(state)
				return p.parseArrowFunction()
			}

			// Not an arrow function, restore position
			p.restoreState(tempState)
		}

		// Not an async arrow function or async function expression, restore
		p.restoreState(state)
	}

	// Check for generic arrow function: <T>(x: T) => T or <T = unknown>(x: T) => T
	if p.match("<") {
		state := p.saveState()
		p.advance()
		p.skipWhitespaceAndComments()

		// Try to determine if this is a generic arrow function
		// Look for pattern: <identifier [extends ...] [= ...]>
		isGenericArrow := false
		if p.matchIdentifier() {
			// Skip type parameter name
			p.advanceWord()
			p.skipWhitespaceAndComments()

			// Skip extends clause if present
			if p.match("extends") {
				p.advanceString(7)
				p.skipWhitespaceAndComments()
				p.skipTypeAnnotation()
				p.skipWhitespaceAndComments()
			}

			// Skip default type if present
			if p.match("=") {
				p.advance()
				p.skipWhitespaceAndComments()
				p.skipTypeAnnotation()
				p.skipWhitespaceAndComments()
			}

			// Check for comma (multiple type params) or closing >
			if p.match(",") || p.match(">") {
				// Skip remaining type parameters
				depth := 1
				for depth > 0 && !p.isAtEnd() {
					if p.match("<") {
						depth++
						p.advance()
					} else if p.match(">") {
						depth--
						p.advance()
					} else {
						p.advance()
					}
				}

				p.skipWhitespaceAndComments()

				// Check if followed by (
				if p.match("(") {
					isGenericArrow = true
				}
			}
		}

		if isGenericArrow {
			p.restoreState(state)
			return p.parseArrowFunction()
		}

		// Try to parse as type assertion: <Type>expression
		// Look for pattern: <Type> followed by expression (not an operator)
		p.restoreState(state)
		p.advance() // consume <
		p.skipWhitespaceAndComments()

		// Try to skip the type
		canBeTypeAssertion := false
		if p.matchIdentifier() {
			p.skipTypeAnnotation()
			p.skipWhitespaceAndComments()
			// Check if followed by >
			if p.match(">") {
				p.advance()
				p.skipWhitespaceAndComments()
				// Check if followed by something that can start an expression
				// (not an operator like <, >, =, etc.)
				if p.match("{") || p.match("[") || p.match("(") || p.matchIdentifier() ||
					p.match("\"") || p.match("'") || p.match("`") || p.matchNumber() {
					canBeTypeAssertion = true
				}
			}
		}

		if canBeTypeAssertion {
			// Parse the expression after the type assertion
			expr, err := p.parseUnaryExpression()
			if err != nil {
				return nil, err
			}
			// Return the expression (type assertion is compile-time only)
			return expr, nil
		}

		// Not a type assertion, restore
		p.restoreState(state)
	}

	// Handle parentheses (could be grouped expression or arrow function params)
	if p.match("(") {
		state := p.saveState()

		// Try to parse as arrow function parameters
		p.advance()
		p.skipWhitespaceAndComments()

		// Check if this looks like arrow function params
		isArrowFunc := false
		if p.match(")") {
			// Empty params () => ... or (): Type => ...
			p.advance()
			p.skipWhitespaceAndComments()
			// Check for return type annotation
			if p.match(":") {
				p.advance()
				p.skipWhitespaceAndComments()
				p.skipTypeAnnotation()
				p.skipWhitespaceAndComments()
			}
			if p.match("=") && p.peek(1) == ">" {
				isArrowFunc = true
			}
		} else {
			// Non-empty params heuristic
			depth := 1
			for depth > 0 && !p.isAtEnd() {
				if p.match("(") {
					depth++
				} else if p.match(")") {
					depth--
					if depth == 0 {
						break
					}
				}
				p.advance()
			}

			if p.match(")") {
				p.advance() // consume )
				p.skipWhitespaceAndComments()
				if p.match(":") {
					p.advance()
					p.skipWhitespaceAndComments()
					p.skipTypeAnnotation()
					p.skipWhitespaceAndComments()
				}
				if p.match("=") && p.peek(1) == ">" {
					isArrowFunc = true
				}
			}
		}

		if isArrowFunc {
			p.restoreState(state)
			return p.parseArrowFunction()
		}

		// If not arrow function, restore and parse as grouped expression
		p.restoreState(state)
		p.advance() // consume (
		expr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if !p.match(")") {
			return nil, fmt.Errorf("expected ')' after expression at %s", p.currentPos())
		}
		p.advance() // consume )
		return expr, nil
	}

	// Single identifier arrow function: x => expr
	if p.matchIdentifier() {
		state := p.saveState()
		p.advanceWord()
		p.skipWhitespaceAndComments()

		if p.match("=") && p.peek(1) == ">" {
			// This is an arrow function
			p.restoreState(state)
			return p.parseArrowFunction()
		}

		// Not an arrow function, restore and parse as identifier
		p.restoreState(state)
	}

	// new expression
	if p.matchKeyword("new") {
		return p.parseNewExpression()
	}

	// this expression
	if p.matchKeyword("this") {
		startPos := p.currentPos()
		p.advanceWord()
		return &ast.ThisExpression{
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// class expression: class Name { ... } or class { ... }
	if p.matchKeyword("class") {
		// Parse as class declaration/expression
		classDecl, err := p.parseClassDeclaration(false)
		if err != nil {
			return nil, err
		}
		// Return the class declaration as an expression
		// In TypeScript, class declarations can be used as expressions
		return &ast.ClassExpression{
			Class:    classDecl,
			Position: classDecl.Position,
			EndPos:   classDecl.EndPos,
		}, nil
	}

	// super expression
	if p.matchKeyword("super") {
		startPos := p.currentPos()
		p.advanceWord()
		return &ast.SuperExpression{
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// yield expression (for generator functions)
	if p.matchKeyword("yield") {
		startPos := p.currentPos()
		p.advanceWord()
		p.skipWhitespaceAndComments()

		// Check for yield* (delegate)
		delegate := false
		if p.match("*") {
			delegate = true
			p.advance()
			p.skipWhitespaceAndComments()
		}

		// Parse the argument (value to yield)
		var argument ast.Expression
		if !p.match(";") && !p.match("}") && !p.match("\n") && !p.isAtEnd() {
			arg, err := p.parseAssignmentExpression()
			if err == nil {
				argument = arg
			}
		}

		return &ast.YieldExpression{
			Argument: argument,
			Delegate: delegate,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Regex literal
	if p.match("/") {
		startPos := p.currentPos()
		p.advance() // consume /

		inCharClass := false
		for !p.isAtEnd() {
			if p.source[p.pos] == '\\' {
				p.advance()
				if !p.isAtEnd() {
					p.advance()
				}
			} else if p.source[p.pos] == '[' && !inCharClass {
				inCharClass = true
				p.advance()
			} else if p.source[p.pos] == ']' && inCharClass {
				inCharClass = false
				p.advance()
			} else if p.source[p.pos] == '/' && !inCharClass {
				p.advance() // consume closing /
				for !p.isAtEnd() && (unicode.IsLetter(rune(p.source[p.pos])) || unicode.IsDigit(rune(p.source[p.pos]))) {
					p.advance()
				}
				break
			} else {
				p.advance()
			}
		}

		raw := string(p.source[startPos.Column-1 : p.pos])
		return &ast.Literal{
			Value:    raw,
			Raw:      raw,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	if p.matchString() {
		startPos := p.currentPos()
		str := p.advanceStringLiteral()
		return &ast.Literal{
			Value:    str[1 : len(str)-1], // Remove quotes
			Raw:      str,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Array literal
	if p.match("[") {
		return p.parseArrayLiteral()
	}

	// Object literal
	if p.match("{") {
		return p.parseObjectLiteral()
	}

	// Function expression
	if p.matchKeyword("function") {
		return p.parseFunctionExpression()
	}

	// Number literal
	if p.matchNumber() {
		startPos := p.currentPos()
		num := p.advanceNumber()
		return &ast.Literal{
			Value:    num,
			Raw:      num,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Boolean literal
	if p.matchKeyword("true", "false") {
		startPos := p.currentPos()
		if debugParserEnabled {
			fmt.Fprintf(os.Stderr, "DEBUG: Boolean found at pos=%d, line=%d, col=%d\n", p.pos, p.line, p.column)
		}
		valStr := p.advanceWord()
		if debugParserEnabled {
			fmt.Fprintf(os.Stderr, "DEBUG: After advanceWord pos=%d, line=%d, col=%d\n", p.pos, p.line, p.column)
		}
		// Convert string to bool
		boolVal := valStr == "true"
		return &ast.Literal{
			Value:    boolVal,
			Raw:      valStr,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Null literal
	if p.matchKeyword("null") {
		startPos := p.currentPos()
		val := p.advanceWord()
		return &ast.Literal{
			Value:    nil, // null should be nil, not the string "null"
			Raw:      val,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Undefined
	if p.matchKeyword("undefined") {
		startPos := p.currentPos()
		val := p.advanceWord()
		return &ast.Identifier{
			Name:     val,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	if p.matchIdentifier() {
		return p.parseIdentifier()
	}

	return nil, nil
}

func (p *parser) parseIdentifier() (*ast.Identifier, error) {
	startPos := p.currentPos()

	// Check first character
	ch := p.source[p.pos]
	if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$' || ch > 127) {
		return nil, fmt.Errorf("expected identifier at %s", startPos)
	}

	name := ""
	for !p.isAtEnd() {
		ch = p.source[p.pos]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '$' || ch > 127 {
			name += string(ch)
			p.advance()
		} else {
			break
		}
	}

	return &ast.Identifier{
		Name:     name,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

// parseIdentifierWithGenerics parses an identifier that may have generic type arguments
// This is used for expressions like new Map<K, V>() where Map is followed by <K, V>
func (p *parser) parseIdentifierWithGenerics() (ast.Expression, error) {
	startPos := p.currentPos()

	if !p.matchIdentifier() {
		return nil, fmt.Errorf("expected identifier at %s", startPos)
	}

	name := p.advanceWord()

	// Check if next character is '<' and skip until matching '>'. Arrow
	// functions inside type arguments (`Map<K, (() => void)[]>`) contain `=>`;
	// its `>` is not a closing type-argument bracket.
	p.skipWhitespaceAndComments()
	if p.match("<") {
		p.advance() // consume '<'
		depth := 1
		for !p.isAtEnd() && depth > 0 {
			if p.match("<") {
				depth++
				p.advance()
			} else if p.match(">") {
				isArrow := p.pos > 0 && p.source[p.pos-1] == '='
				p.advance()
				if !isArrow {
					depth--
					if depth == 0 {
						break
					}
				}
			} else {
				p.advance()
			}
		}
		if depth != 0 {
			return nil, fmt.Errorf("unmatched '<' in generic type")
		}
	}

	return &ast.Identifier{
		Name:     name,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseParameterList() ([]*ast.Parameter, error) {
	var params []*ast.Parameter

	iterations := 0
	for !p.match(")") && !p.isAtEnd() && iterations < maxParserIterations {
		iterations++
		p.skipWhitespaceAndComments()

		// Check for rest parameter: ...identifier
		isRest := false
		if p.match("...") {
			isRest = true
			p.advanceString(3)
			p.skipWhitespaceAndComments()
		}

		// Check for destructuring patterns
		var id *ast.Identifier
		var err error

		if p.match("{") || p.match("[") {
			// Handle destructuring pattern - extract individual names
			startPos := p.currentPos()
			openChar := p.source[p.pos]
			closeChar := byte('}')
			isObjectPattern := openChar == '{'
			if openChar == '[' {
				closeChar = ']'
			}

			p.advance() // consume opening { or [
			p.skipWhitespaceAndComments()

			// Extract parameter names from the destructuring pattern
			var extractedNames []string
			depth := 1
			currentName := ""

			for depth > 0 && !p.isAtEnd() {
				ch := p.source[p.pos]

				if ch == openChar {
					depth++
					p.advance()
				} else if ch == closeChar {
					depth--
					if depth == 0 {
						// Add current name if exists
						if currentName != "" {
							extractedNames = append(extractedNames, strings.TrimSpace(currentName))
							currentName = ""
						}
					}
					p.advance()
				} else if ch == ',' && depth == 1 {
					// End of one binding
					if currentName != "" {
						extractedNames = append(extractedNames, strings.TrimSpace(currentName))
						currentName = ""
					}
					p.advance()
					p.skipWhitespaceAndComments()
				} else if ch == ':' && isObjectPattern && depth == 1 {
					// In object pattern, skip the rename part (e.g., {oldName: newName})
					// We want to capture 'newName', not 'oldName'
					currentName = ""
					p.advance()
					p.skipWhitespaceAndComments()
				} else if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$' ||
					(currentName != "" && ch >= '0' && ch <= '9') || ch > 127 {
					currentName += string(ch)
					p.advance()
				} else if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
					p.skipWhitespaceAndComments()
				} else {
					// Other characters (like =, ..., etc.), skip
					p.advance()
				}
			}

			p.skipWhitespaceAndComments()
			var paramType ast.TypeNode
			if p.match(":") {
				p.advance()
				p.skipWhitespaceAndComments()
				paramType, err = p.parseTypeAnnotation()
				if err != nil {
					return nil, err
				}
				p.skipWhitespaceAndComments()
			}

			// Create a parameter for each extracted name
			if len(extractedNames) > 0 {
				for _, name := range extractedNames {
					if name != "" {
						paramId := &ast.Identifier{
							Name:     name,
							Position: startPos,
							EndPos:   p.currentPos(),
						}
						params = append(params, &ast.Parameter{
							ID:        paramId,
							ParamType: paramType,
							Optional:  false,
							Rest:      isRest,
							Position:  startPos,
							EndPos:    p.currentPos(),
						})
					}
				}
			} else {
				// Fallback: create placeholder if no names were extracted
				id = &ast.Identifier{
					Name:     "destructured_param",
					Position: startPos,
					EndPos:   p.currentPos(),
				}
				params = append(params, &ast.Parameter{
					ID:        id,
					ParamType: paramType,
					Optional:  false,
					Rest:      isRest,
					Position:  startPos,
					EndPos:    p.currentPos(),
				})
			}

			// Skip to next parameter (comma or closing paren)
			p.skipWhitespaceAndComments()
			if !p.match(",") && !p.match(")") {
				// Skip any remaining characters until comma or closing paren
				for !p.match(",") && !p.match(")") && !p.isAtEnd() {
					p.advance()
				}
			}
			if p.match(",") {
				p.advance()
			}
			p.skipWhitespaceAndComments()
			continue
		} else {
			id, err = p.parseIdentifier()
			if err != nil {
				return nil, err
			}
		}

		// Optional parameter marker: name?
		optional := false
		p.skipWhitespaceAndComments()
		if p.match("?") {
			optional = true
			p.advance()
			p.skipWhitespaceAndComments()
		}

		// Handle optional type annotation
		var paramType ast.TypeNode
		if p.match(":") {
			p.advance() // consume ':'
			p.skipWhitespaceAndComments()

			paramType, err = p.parseTypeAnnotation()
			if err != nil {
				return nil, err
			}
		}

		// Handle default value (= expression)
		var defaultValue ast.Expression
		p.skipWhitespaceAndComments()
		if p.match("=") {
			p.advance() // consume '='
			p.skipWhitespaceAndComments()

			// Parse and store the default value expression
			defaultValue, err = p.parseAssignmentExpression()
			if err != nil {
				return nil, err
			}
		}

		param := &ast.Parameter{
			ID:        id,
			ParamType: paramType,
			Optional:  optional || defaultValue != nil,
			Rest:      isRest,
			Default:   defaultValue,
			Position:  id.Pos(),
			EndPos:    p.currentPos(),
		}

		params = append(params, param)

		p.skipWhitespaceAndComments()
		if p.match(",") {
			p.advance()
			p.skipWhitespaceAndComments()
		}
	}

	return params, nil
}

func (p *parser) parseImportDeclaration() (*ast.ImportDeclaration, error) {
	startPos := p.currentPos()

	p.consumeKeyword("import")
	p.skipWhitespaceAndComments()

	// Check for "import type" (TypeScript type-only imports)
	if p.matchKeyword("type") {
		p.consumeKeyword("type")
		p.skipWhitespaceAndComments()
	}

	var specifiers []ast.ImportSpecifier

	// Handle different import styles
	if p.match("*") {
		// import * as name from "module"
		p.advance() // consume '*'
		p.skipWhitespaceAndComments()

		if !p.matchKeyword("as") {
			return nil, fmt.Errorf("expected 'as' after '*' in import")
		}
		p.advanceWord() // consume 'as'
		p.skipWhitespaceAndComments()

		local, err := p.parseIdentifier()
		if err != nil {
			return nil, err
		}

		specifiers = append(specifiers, ast.ImportSpecifier{
			Imported: &ast.Identifier{Name: "*", Position: startPos, EndPos: p.currentPos()},
			Local:    local,
			Position: startPos,
			EndPos:   p.currentPos(),
		})

		p.skipWhitespaceAndComments()
	} else if p.match("{") {
		// import { name1, name2 } from "module"
		p.advance() // consume '{'
		p.skipWhitespaceAndComments()

		iterations := 0
		for !p.match("}") && !p.isAtEnd() && iterations < maxParserIterations {
			iterations++
			imported, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}

			local := imported // by default, local name is the same as imported

			p.skipWhitespaceAndComments()
			if p.matchKeyword("as") {
				p.advanceWord() // consume 'as'
				p.skipWhitespaceAndComments()

				local, err = p.parseIdentifier()
				if err != nil {
					return nil, err
				}

				p.skipWhitespaceAndComments()
			}

			specifiers = append(specifiers, ast.ImportSpecifier{
				Imported: imported,
				Local:    local,
				Position: imported.Pos(),
				EndPos:   p.currentPos(),
			})

			if p.match(",") {
				p.advance()
				p.skipWhitespaceAndComments()
			}
		}

		if !p.match("}") {
			return nil, fmt.Errorf("expected '}' after import specifiers")
		}
		p.advance() // consume '}'
		p.skipWhitespaceAndComments()
	} else {
		// import name from "module" (default import)
		// or import name, { named } from "module" (default + named imports)
		local, err := p.parseIdentifier()
		if err != nil {
			return nil, err
		}

		specifiers = append(specifiers, ast.ImportSpecifier{
			Local:    local,
			Position: startPos,
			EndPos:   p.currentPos(),
		})

		p.skipWhitespaceAndComments()

		// Check for comma followed by named imports
		// Example: import React, { useState } from 'react';
		if p.match(",") {
			p.advance() // consume ','
			p.skipWhitespaceAndComments()

			// Check for "type" keyword before opening brace
			if p.matchKeyword("type") {
				p.consumeKeyword("type")
				p.skipWhitespaceAndComments()
			}

			// Now expect { for named imports
			if !p.match("{") {
				return nil, fmt.Errorf("expected '{' after ',' in import declaration")
			}
			p.advance() // consume '{'
			p.skipWhitespaceAndComments()

			// Parse named imports
			iterations := 0
			for !p.match("}") && !p.isAtEnd() && iterations < maxParserIterations {
				iterations++

				// Check for "type" keyword before individual import
				if p.matchKeyword("type") {
					p.consumeKeyword("type")
					p.skipWhitespaceAndComments()
				}

				imported, err := p.parseIdentifier()
				if err != nil {
					return nil, err
				}

				localNamed := imported // by default, local name is the same as imported

				p.skipWhitespaceAndComments()
				if p.matchKeyword("as") {
					p.advanceWord() // consume 'as'
					p.skipWhitespaceAndComments()

					localNamed, err = p.parseIdentifier()
					if err != nil {
						return nil, err
					}

					p.skipWhitespaceAndComments()
				}

				specifiers = append(specifiers, ast.ImportSpecifier{
					Imported: imported,
					Local:    localNamed,
					Position: imported.Pos(),
					EndPos:   p.currentPos(),
				})

				if p.match(",") {
					p.advance()
					p.skipWhitespaceAndComments()
				}
			}

			if !p.match("}") {
				return nil, fmt.Errorf("expected '}' after import specifiers")
			}
			p.advance() // consume '}'
			p.skipWhitespaceAndComments()
		}
	}

	// Handle 'from' clause - consume 'from' keyword
	if !p.matchKeyword("from") {
		return nil, fmt.Errorf("expected 'from' in import declaration")
	}
	p.advanceWord() // consume 'from'

	// Parse module source - ensure we skip whitespace first
	p.skipWhitespaceAndComments()

	if p.pos >= len(p.source) {
		return nil, fmt.Errorf("unexpected end of input, expected module specifier")
	}

	// Parse the string literal
	source, err := p.parseStringLiteral()
	if err != nil {
		return nil, fmt.Errorf("expected module specifier in import")
	}

	// Optional semicolon
	p.skipWhitespaceAndComments()
	if p.match(";") {
		p.advance()
	}

	return &ast.ImportDeclaration{
		Specifiers: specifiers,
		Source: &ast.Literal{
			Value:    source[1 : len(source)-1], // remove quotes
			Raw:      source,
			Position: startPos,
			EndPos:   p.currentPos(),
		},
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseExportDeclaration() (*ast.ExportDeclaration, error) {
	startPos := p.currentPos()

	p.consumeKeyword("export")
	p.skipWhitespaceAndComments()

	// Handle export * from "module" or export * as name from "module"
	if p.match("*") {
		p.advance() // consume '*'
		p.skipWhitespaceAndComments()

		var exported *ast.Identifier
		if p.matchKeyword("as") {
			p.advanceWord() // consume 'as'
			p.skipWhitespaceAndComments()

			var err error
			exported, err = p.parseIdentifier()
			if err != nil {
				return nil, err
			}
			p.skipWhitespaceAndComments()
		}

		if !p.matchKeyword("from") {
			return nil, fmt.Errorf("expected 'from' after export *")
		}
		p.advanceWord() // consume 'from'
		p.skipWhitespaceAndComments()

		sourceStr, err := p.parseStringLiteral()
		if err != nil {
			return nil, fmt.Errorf("expected module specifier in export")
		}

		source := &ast.Literal{
			Value:    sourceStr[1 : len(sourceStr)-1], // remove quotes
			Raw:      sourceStr,
			Position: startPos,
			EndPos:   p.currentPos(),
		}

		// Optional semicolon
		p.skipWhitespaceAndComments()
		if p.match(";") {
			p.advance()
		}

		return &ast.ExportDeclaration{
			Source:     source,
			IsWildcard: true,
			Exported:   exported,
			Position:   startPos,
			EndPos:     p.currentPos(),
		}, nil
	}

	// Handle export default
	if p.matchKeyword("default") {
		p.advanceWord() // consume 'default'
		p.skipWhitespaceAndComments()

		// Parse the default export value
		var declaration ast.Statement

		if p.matchKeyword("function") {
			funcDecl, err := p.parseFunctionDeclaration()
			if err != nil {
				return nil, err
			}
			declaration = funcDecl
		} else if p.matchKeyword("class") {
			classDecl, err := p.parseClassDeclaration(false)
			if err != nil {
				return nil, err
			}
			declaration = classDecl
		} else if p.matchKeyword("interface") {
			interfaceDecl, err := p.parseInterfaceDeclaration()
			if err != nil {
				return nil, err
			}
			declaration = interfaceDecl
		} else if p.matchKeyword("type") {
			typeDecl, err := p.parseTypeAliasDeclaration()
			if err != nil {
				return nil, err
			}
			declaration = typeDecl
		} else if p.matchKeyword("var", "let", "const") {
			varDecl, err := p.parseVariableDeclaration()
			if err != nil {
				return nil, err
			}
			declaration = varDecl
		} else {
			// Expression as default export
			expr, err := p.parseExpression()
			if err != nil {
				return nil, err
			}

			declaration = &ast.ExpressionStatement{
				Expression: expr,
				Position:   expr.Pos(),
				EndPos:     p.currentPos(),
			}
		}

		// Optional semicolon
		p.skipWhitespaceAndComments()
		if p.match(";") {
			p.advance()
		}

		return &ast.ExportDeclaration{
			Declaration: declaration,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	// Handle export { name1, name2 }
	if p.match("{") {
		p.advance() // consume '{'
		p.skipWhitespaceAndComments()

		var specifiers []ast.ExportSpecifier

		iterations := 0
		for !p.match("}") && !p.isAtEnd() && iterations < maxParserIterations {
			iterations++
			local, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}

			exported := local // by default, exported name is the same as local

			p.skipWhitespaceAndComments()
			if p.matchKeyword("as") {
				p.advanceWord() // consume 'as'
				p.skipWhitespaceAndComments()

				exported, err = p.parseIdentifier()
				if err != nil {
					return nil, err
				}

				p.skipWhitespaceAndComments()
			}

			specifiers = append(specifiers, ast.ExportSpecifier{
				Local:    local,
				Exported: exported,
				Position: local.Pos(),
				EndPos:   p.currentPos(),
			})

			if p.match(",") {
				p.advance()
				p.skipWhitespaceAndComments()
			}
		}

		if !p.match("}") {
			return nil, fmt.Errorf("expected '}' after export specifiers")
		}
		p.advance() // consume '}'
		p.skipWhitespaceAndComments()

		// Handle 'from' clause for re-exports
		var source *ast.Literal
		if p.matchKeyword("from") {
			p.advanceWord() // consume 'from'
			p.skipWhitespaceAndComments()

			sourceStr, err := p.parseStringLiteral()
			if err != nil {
				return nil, fmt.Errorf("expected module specifier in export")
			}

			source = &ast.Literal{
				Value:    sourceStr[1 : len(sourceStr)-1], // remove quotes
				Raw:      sourceStr,
				Position: startPos,
				EndPos:   p.currentPos(),
			}
		}

		// Optional semicolon
		p.skipWhitespaceAndComments()
		if p.match(";") {
			p.advance()
		}

		return &ast.ExportDeclaration{
			Specifiers: specifiers,
			Source:     source,
			Position:   startPos,
			EndPos:     p.currentPos(),
		}, nil
	}

	// Handle export async function
	if p.matchKeyword("async") {
		p.advanceWord() // consume 'async'
		p.skipWhitespaceAndComments()

		if !p.matchKeyword("function") {
			return nil, fmt.Errorf("expected 'function' after 'export async'")
		}

		funcDecl, err := p.parseFunctionDeclaration()
		if err != nil {
			return nil, err
		}
		funcDecl.Async = true

		return &ast.ExportDeclaration{
			Declaration: funcDecl,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	// Handle export enum
	if p.matchKeyword("enum") {
		enumDecl, err := p.parseEnumDeclaration()
		if err != nil {
			return nil, err
		}
		return &ast.ExportDeclaration{
			Declaration: enumDecl,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	// Handle export of declarations (function, class, etc.)
	if p.matchKeyword("function") {
		// For exported functions, we need to handle both named and default exports
		funcDecl, err := p.parseFunctionDeclaration()
		if err != nil {
			return nil, err
		}

		return &ast.ExportDeclaration{
			Declaration: funcDecl,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	if p.matchKeyword("var", "let", "const") {
		varDecl, err := p.parseVariableDeclaration()
		if err != nil {
			return nil, err
		}

		return &ast.ExportDeclaration{
			Declaration: varDecl,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	if p.matchKeyword("type") {
		typeAliasDecl, err := p.parseTypeAliasDeclaration()
		if err != nil {
			return nil, err
		}

		return &ast.ExportDeclaration{
			Declaration: typeAliasDecl,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	if p.matchKeyword("interface") {
		interfaceDecl, err := p.parseInterfaceDeclaration()
		if err != nil {
			return nil, err
		}

		return &ast.ExportDeclaration{
			Declaration: interfaceDecl,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	if p.matchKeyword("class") {
		classDecl, err := p.parseClassDeclaration(false)
		if err != nil {
			return nil, err
		}

		return &ast.ExportDeclaration{
			Declaration: classDecl,
			Position:    startPos,
			EndPos:      p.currentPos(),
		}, nil
	}

	return nil, fmt.Errorf("unexpected token after 'export'")
}

// Helper functions
func (p *parser) currentPos() ast.Position {
	return ast.Position{
		Line:   p.line,
		Column: p.column,
		Offset: p.pos,
	}
}

func (p *parser) isAtEnd() bool {
	return p.pos >= len(p.source)
}

func (p *parser) current() string {
	if p.isAtEnd() {
		return ""
	}
	return string(p.source[p.pos])
}

func (p *parser) advance() string {
	if p.isAtEnd() {
		return ""
	}

	r, width := utf8.DecodeRuneInString(p.source[p.pos:])
	p.pos += width

	if r == '\n' {
		p.line++
		p.column = 1
	} else {
		p.column++
	}

	if debugParserEnabled {
		fmt.Fprintf(os.Stderr, "ADVANCE: char='%c' pos=%d col=%d\n", r, p.pos, p.column)
	}

	return string(r)
}

func (p *parser) peek(offset int) string {
	pos := p.pos + offset
	if pos >= len(p.source) {
		return ""
	}
	return string(p.source[pos])
}

func (p *parser) match(expected string) bool {
	return p.peekString(len(expected)) == expected
}

func (p *parser) matchKeyword(keywords ...string) bool {
	if p.isAtEnd() {
		return false
	}

	word := p.peekWord()
	for _, keyword := range keywords {
		if word == keyword {
			return true
		}
	}
	return false
}

func (p *parser) matchIdentifier() bool {
	if p.isAtEnd() {
		return false
	}

	char := p.source[p.pos]
	// Identificadores pueden empezar con letras (incluyendo Unicode), $ o _
	if isLetter(char) || char == '_' || char == '$' {
		return true
	}
	// Si es un byte alto (>= 0x80), podría ser inicio de carácter Unicode
	if char >= 0x80 {
		// Intentar decodificar como UTF-8
		r, _ := utf8.DecodeRuneInString(p.source[p.pos:])
		return r != utf8.RuneError && (unicode.IsLetter(r) || r == '_' || r == '$')
	}
	return false
}

func (p *parser) matchNumber() bool {
	if p.isAtEnd() {
		return false
	}

	char := p.source[p.pos]
	return isDigit(char)
}

func (p *parser) matchString() bool {
	if p.isAtEnd() {
		return false
	}

	char := p.source[p.pos]
	return char == '"' || char == '\'' || char == '`'
}

func (p *parser) peekWord() string {
	start := p.pos
	for !p.isAtEnd() {
		char := p.source[p.pos]
		// Caracteres ASCII válidos
		if isLetter(char) || isDigit(char) || char == '_' || char == '$' {
			p.pos++
			continue
		}
		// Caracteres Unicode
		if char >= 0x80 {
			r, size := utf8.DecodeRuneInString(p.source[p.pos:])
			if r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
				p.pos += size
				continue
			}
		}
		break
	}

	word := p.source[start:p.pos]
	p.pos = start // Reset position

	if debugParserEnabled {
		fmt.Fprintf(os.Stderr, "PEEKWORD: start=%d restored=%d word='%s'\n", start, p.pos, word)
	}

	return word
}

func (p *parser) peekString(length int) string {
	if p.pos+length > len(p.source) {
		return ""
	}
	return p.source[p.pos : p.pos+length]
}

func (p *parser) consumeKeyword(keywords ...string) string {
	if !p.matchKeyword(keywords...) {
		panic(fmt.Sprintf("expected keyword %v", keywords))
	}
	return p.advanceWord()
}

func (p *parser) expect(expected string) {
	if !p.match(expected) {
		panic(fmt.Sprintf("expected '%s' at %s", expected, p.currentPos()))
	}
	p.advanceString(len(expected))
}

func (p *parser) advanceWord() string {
	var word strings.Builder
	for !p.isAtEnd() {
		char := p.source[p.pos]
		// Caracteres ASCII válidos en identificadores
		if isLetter(char) || isDigit(char) || char == '_' || char == '$' {
			word.WriteByte(char)
			p.advance()
			continue
		}
		// Caracteres Unicode (multibyte)
		if char >= 0x80 {
			r, size := utf8.DecodeRuneInString(p.source[p.pos:])
			if r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_') {
				word.WriteRune(r)
				// Avanzar size bytes
				for i := 0; i < size; i++ {
					p.advance()
				}
				continue
			}
		}
		break
	}
	return word.String()
}

func (p *parser) advanceString(length int) {
	for i := 0; i < length; i++ {
		p.advance()
	}
}

func (p *parser) advanceNumber() string {
	var num strings.Builder
	for !p.isAtEnd() && (isDigit(p.source[p.pos]) || p.source[p.pos] == '.' || p.source[p.pos] == '_') {
		if p.source[p.pos] != '_' {
			num.WriteByte(p.source[p.pos])
		}
		p.advance()
	}

	// Check for BigInt suffix 'n'
	if !p.isAtEnd() && p.source[p.pos] == 'n' {
		num.WriteByte(p.source[p.pos])
		p.advance()
	}

	return num.String()
}

func (p *parser) advanceStringLiteral() string {
	var str strings.Builder
	quote := p.source[p.pos]
	str.WriteByte(quote)
	p.advance() // Consume opening quote

	// For template strings (backticks), we need special handling
	isTemplate := quote == '`'

	for !p.isAtEnd() && p.source[p.pos] != quote {
		if p.source[p.pos] == '\\' && !p.isAtEnd() {
			str.WriteByte(p.source[p.pos]) // Write backslash
			p.advance()
			if !p.isAtEnd() {
				str.WriteByte(p.source[p.pos]) // Write escaped character
				p.advance()
			}
		} else if isTemplate && p.source[p.pos] == '$' && p.peek(1) == "{" {
			// Handle template interpolation ${...}
			// For now, just include it as-is in the string
			str.WriteByte(p.source[p.pos])
			p.advance()
			if !p.isAtEnd() && p.source[p.pos] == '{' {
				str.WriteByte(p.source[p.pos])
				p.advance()

				// Find matching closing brace
				braceCount := 1
				for !p.isAtEnd() && braceCount > 0 {
					if p.source[p.pos] == '{' {
						braceCount++
					} else if p.source[p.pos] == '}' {
						braceCount--
					}
					str.WriteByte(p.source[p.pos])
					p.advance()
				}
			}
		} else {
			str.WriteByte(p.source[p.pos])
			p.advance()
		}
	}

	if !p.isAtEnd() {
		str.WriteByte(p.source[p.pos]) // Closing quote
		p.advance()
	}

	return str.String()
}

func (p *parser) skipWhitespaceAndComments() {
	iterations := 0
	for !p.isAtEnd() && iterations < maxParserIterations {
		iterations++
		char := p.source[p.pos]

		if char == ' ' || char == '\t' || char == '\r' || char == '\n' {
			p.advance()
			continue
		}

		// Single-line comment (including compiler directives like // @filename:)
		if char == '/' && p.pos+1 < len(p.source) && p.source[p.pos+1] == '/' {
			p.advance()
			p.advance()
			// Skip entire line including compiler directives
			for !p.isAtEnd() && p.source[p.pos] != '\n' {
				p.advance()
			}
			// Also consume the newline
			if !p.isAtEnd() && p.source[p.pos] == '\n' {
				p.advance()
			}
			continue
		}

		// Multi-line comment (including JSDoc)
		if char == '/' && p.pos+1 < len(p.source) && p.source[p.pos+1] == '*' {
			p.advance()
			p.advance()
			commentIter := 0
			for !p.isAtEnd() && commentIter < maxParserIterations {
				commentIter++
				if p.source[p.pos] == '*' && p.pos+1 < len(p.source) && p.source[p.pos+1] == '/' {
					p.advance()
					p.advance()
					break // Exit the inner for loop
				}
				p.advance()
			}
			continue
		}

		break // No whitespace or comment found
	}
}

func isLetter(char byte) bool {
	// Soporte básico ASCII más $
	if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || char == '$' || char == '_' {
		return true
	}
	// Para Unicode, necesitamos convertir a rune
	if char >= 0x80 { // Caracteres multibyte UTF-8
		return true
	}
	return false
}

func isDigit(char byte) bool {
	return char >= '0' && char <= '9'
}

// parseStringLiteral parses a string literal
func (p *parser) parseStringLiteral() (string, error) {
	p.skipWhitespaceAndComments()

	if p.pos >= len(p.source) {
		return "", fmt.Errorf("unexpected end of input, expected string literal")
	}

	start := p.pos

	// Check for single or double quotes
	if p.match("\"") || p.match("'") {
		quote := p.source[p.pos]
		p.advance() // consume opening quote

		// Find the closing quote
		for p.pos < len(p.source) && p.source[p.pos] != quote {
			if p.source[p.pos] == '\\' {
				p.advance() // skip escape character
				if p.pos < len(p.source) {
					p.advance() // skip escaped character
				}
			} else {
				p.advance()
			}
		}

		if p.pos >= len(p.source) {
			return "", fmt.Errorf("unterminated string literal")
		}

		p.advance() // consume closing quote
		return p.source[start:p.pos], nil
	}

	return "", fmt.Errorf("expected string literal")
}

// parseTryStatement parses try-catch-finally statements
func (p *parser) parseTryStatement() (ast.Statement, error) {
	startPos := p.currentPos()

	// Consume 'try'
	p.advanceWord()
	p.skipWhitespaceAndComments()

	// Parse try block (required)
	if !p.match("{") {
		return nil, fmt.Errorf("expected '{' after 'try' at %s", p.currentPos())
	}

	tryBlock, err := p.parseBlockStatement()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	var handler *ast.CatchClause
	var finalizer *ast.BlockStatement

	// Parse catch clause (optional)
	if p.matchKeyword("catch") {
		catchStartPos := p.currentPos()
		p.advanceWord()
		p.skipWhitespaceAndComments()

		var param *ast.Identifier

		// Parse catch parameter (optional in modern JavaScript/TypeScript)
		if p.match("(") {
			p.advance()
			p.skipWhitespaceAndComments()

			if !p.match(")") {
				// Parse parameter name
				paramName := p.advanceWord()
				if paramName == "" {
					return nil, fmt.Errorf("expected parameter name in catch clause at %s", p.currentPos())
				}

				param = &ast.Identifier{
					Name:     paramName,
					Position: p.currentPos(),
					EndPos:   p.currentPos(),
				}

				// Skip optional type annotation for catch parameter
				p.skipWhitespaceAndComments()
				if p.match(":") {
					p.advance()
					p.skipWhitespaceAndComments()
					p.skipTypeAnnotation()
				}

				p.skipWhitespaceAndComments()
			}

			if !p.match(")") {
				return nil, fmt.Errorf("expected ')' after catch parameter at %s", p.currentPos())
			}
			p.advance()
			p.skipWhitespaceAndComments()
		}

		// Parse catch block (required)
		if !p.match("{") {
			return nil, fmt.Errorf("expected '{' after catch clause at %s", p.currentPos())
		}

		catchBlock, err := p.parseBlockStatement()
		if err != nil {
			return nil, err
		}

		handler = &ast.CatchClause{
			Param:    param,
			Body:     catchBlock,
			Position: catchStartPos,
			EndPos:   catchBlock.End(),
		}

		p.skipWhitespaceAndComments()
	}

	// Parse finally block (optional)
	if p.matchKeyword("finally") {
		p.advanceWord()
		p.skipWhitespaceAndComments()

		if !p.match("{") {
			return nil, fmt.Errorf("expected '{' after 'finally' at %s", p.currentPos())
		}

		finalizerBlock, err := p.parseBlockStatement()
		if err != nil {
			return nil, err
		}

		finalizer = finalizerBlock
	}

	// At least one of catch or finally must be present
	if handler == nil && finalizer == nil {
		return nil, fmt.Errorf("missing catch or finally after try at %s", startPos)
	}

	// Determine end position from the last component
	var endPos ast.Position
	if finalizer != nil {
		endPos = finalizer.End()
	} else if handler != nil {
		endPos = handler.End()
	} else {
		endPos = tryBlock.End()
	}

	return &ast.TryStatement{
		Block:     tryBlock,
		Handler:   handler,
		Finalizer: finalizer,
		Position:  startPos,
		EndPos:    endPos,
	}, nil
}

// parseThrowStatement parses throw statements
func (p *parser) parseThrowStatement() (ast.Statement, error) {
	startPos := p.currentPos()

	// Consume 'throw'
	p.advanceWord()

	// Note: In JavaScript/TypeScript, there must be no line terminator between 'throw' and its expression
	// For simplicity, we'll just skip whitespace but not newlines for now
	// In a production parser, you'd need to track if you crossed a newline

	p.skipWhitespaceAndComments()

	// Parse the expression to throw
	expr, err := p.parseExpression()
	if err != nil {
		return nil, err
	}

	if expr == nil {
		return nil, fmt.Errorf("expected expression after 'throw' at %s", p.currentPos())
	}

	// Optional semicolon
	p.skipWhitespaceAndComments()
	if p.match(";") {
		p.advance()
	}

	return &ast.ThrowStatement{
		Argument: expr,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

// parseArrayLiteral parses an array literal [1, 2, 3]
func (p *parser) parseArrayLiteral() (*ast.ArrayExpression, error) {
	startPos := p.currentPos()

	p.expect("[")
	p.skipWhitespaceAndComments()

	var elements []ast.Expression

	iterations := 0
	for !p.match("]") && !p.isAtEnd() && iterations < maxParserIterations {
		iterations++

		if p.match("...") {
			startPos := p.currentPos()
			p.advanceString(3)
			p.skipWhitespaceAndComments()
			arg, err := p.parseExpression()
			if err != nil {
				return nil, err
			}
			elements = append(elements, &ast.SpreadElement{
				Argument: arg,
				Position: startPos,
				EndPos:   p.currentPos(),
			})
		} else {
			elem, err := p.parseExpression()
			if err != nil {
				return nil, err
			}

			if elem != nil {
				elements = append(elements, elem)
			}
		}

		p.skipWhitespaceAndComments()
		if p.match(",") {
			p.advance()
			p.skipWhitespaceAndComments()
			// Allow trailing comma
			if p.match("]") {
				break
			}
		} else if !p.match("]") {
			return nil, fmt.Errorf("expected ',' or ']' in array literal")
		}
	}

	if !p.match("]") {
		return nil, fmt.Errorf("expected ']' to close array literal")
	}
	p.advance()

	return &ast.ArrayExpression{
		Elements: elements,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

func (p *parser) parseObjectLiteral() (*ast.ObjectExpression, error) {
	startPos := p.currentPos()

	p.expect("{")
	p.skipWhitespaceAndComments()

	var properties []ast.ObjectPropertyNode

	iterations := 0
	for !p.match("}") && !p.isAtEnd() && iterations < maxParserIterations {
		iterations++
		propStartPos := p.currentPos()

		// Check for spread property: ...identifier
		if p.match("...") {
			p.advanceString(3)
			p.skipWhitespaceAndComments()

			argument, err := p.parseAssignmentExpression()
			if err != nil {
				return nil, err
			}

			spread := &ast.SpreadElement{
				Argument: argument,
				Position: propStartPos,
				EndPos:   p.currentPos(),
			}
			properties = append(properties, spread)
		} else {
			// Check for async modifier (for method shorthand) BEFORE parsing key
			isAsync := false
			if p.matchKeyword("async") {
				isAsync = true
				p.advanceWord()
				p.skipWhitespaceAndComments()
			}

			// Check for getter/setter (ES5: get prop() {} or set prop(value) {})
			isGetter := false
			isSetter := false
			if p.matchKeyword("get") {
				saved := p.saveState()
				p.advanceWord()
				p.skipWhitespaceAndComments()
				if p.match("<") || p.match("(") {
					// `get(...)` / `get<T>(...)` are methods named get,
					// not accessors named after another property.
					p.restoreState(saved)
				} else {
					isGetter = true
				}
			} else if p.matchKeyword("set") {
				saved := p.saveState()
				p.advanceWord()
				p.skipWhitespaceAndComments()
				if p.match("<") || p.match("(") {
					p.restoreState(saved)
				} else {
					isSetter = true
				}
			}

			// Regular property
			var key ast.Expression
			var err error

			// Check for computed property: [expression]
			if p.match("[") {
				p.advance() // consume '['
				p.skipWhitespaceAndComments()

				// Parse the computed key expression
				key, err = p.parseExpression()
				if err != nil {
					return nil, err
				}

				p.skipWhitespaceAndComments()
				if !p.match("]") {
					return nil, fmt.Errorf("expected ']' after computed property key at %s", p.currentPos())
				}
				p.advance() // consume ']'
			} else if p.matchString() {
				str := p.advanceStringLiteral()
				key = &ast.Literal{
					Value:    str[1 : len(str)-1],
					Raw:      str,
					Position: propStartPos,
					EndPos:   p.currentPos(),
				}
			} else if p.matchNumber() {
				num := p.advanceNumber()
				key = &ast.Literal{
					Value:    num,
					Raw:      num,
					Position: propStartPos,
					EndPos:   p.currentPos(),
				}
			} else if p.matchIdentifier() {
				key, err = p.parseIdentifier()
				if err != nil {
					return nil, err
				}
			} else {
				return nil, fmt.Errorf("expected property key or '...' at %s", p.currentPos())
			}

			p.skipWhitespaceAndComments()

			// Check for method shorthand (ES6: method() {} or async method() {} instead of method: function() {})
			// Also handles getters and setters and generic methods: method<T = U>(...)
			var value ast.Expression
			if p.match("<") {
				if _, err = p.parseTypeParameters(); err != nil {
					return nil, err
				}
				p.skipWhitespaceAndComments()
			}
			if p.match("(") {
				// Method shorthand: key() { body } or async key() { body }
				// Or getter: get key() { body }
				// Or setter: set key(value) { body }
				// Parse as a function expression
				p.advance() // consume "("
				p.skipWhitespaceAndComments()

				// Parse parameters using the same logic as parseParameterList
				var params []*ast.Parameter
				paramIterations := 0
				for !p.match(")") && !p.isAtEnd() && paramIterations < maxParserIterations {
					paramIterations++
					p.skipWhitespaceAndComments()

					// Check for destructuring patterns
					if p.match("{") || p.match("[") {
						paramStartPos := p.currentPos()
						openChar := p.source[p.pos]
						closeChar := byte('}')
						isObjectPattern := openChar == '{'
						if openChar == '[' {
							closeChar = ']'
						}

						p.advance() // consume opening { or [
						p.skipWhitespaceAndComments()

						// Extract parameter names from the destructuring pattern
						var extractedNames []string
						depth := 1
						currentName := ""

						for depth > 0 && !p.isAtEnd() {
							ch := p.source[p.pos]

							if ch == openChar {
								depth++
								p.advance()
							} else if ch == closeChar {
								depth--
								if depth == 0 {
									// Add current name if exists
									if currentName != "" {
										extractedNames = append(extractedNames, strings.TrimSpace(currentName))
										currentName = ""
									}
								}
								p.advance()
							} else if ch == ',' && depth == 1 {
								// End of one binding
								if currentName != "" {
									extractedNames = append(extractedNames, strings.TrimSpace(currentName))
									currentName = ""
								}
								p.advance()
								p.skipWhitespaceAndComments()
							} else if ch == ':' && isObjectPattern && depth == 1 {
								// In object pattern, skip the rename part (e.g., {oldName: newName})
								// We want to capture 'newName', not 'oldName'
								currentName = ""
								p.advance()
								p.skipWhitespaceAndComments()
							} else if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$' ||
								(currentName != "" && ch >= '0' && ch <= '9') {
								currentName += string(ch)
								p.advance()
							} else if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
								p.skipWhitespaceAndComments()
							} else {
								// Other characters (like =, ..., etc.), skip
								p.advance()
							}
						}

						p.skipWhitespaceAndComments()

						// Parse type annotation if present
						var paramType ast.TypeNode
						var err error
						if p.match(":") {
							p.advance()
							p.skipWhitespaceAndComments()
							paramType, err = p.parseTypeAnnotation()
							if err != nil {
								return nil, err
							}
							p.skipWhitespaceAndComments()
						}

						// Create a parameter for each extracted name
						if len(extractedNames) > 0 {
							for _, name := range extractedNames {
								if name != "" {
									paramId := &ast.Identifier{
										Name:     name,
										Position: paramStartPos,
										EndPos:   p.currentPos(),
									}
									params = append(params, &ast.Parameter{
										ID:        paramId,
										ParamType: paramType,
										Optional:  false,
										Position:  paramStartPos,
										EndPos:    p.currentPos(),
									})
								}
							}
						} else {
							// Fallback: create placeholder if no names were extracted
							paramId := &ast.Identifier{
								Name:     "destructured_param",
								Position: paramStartPos,
								EndPos:   p.currentPos(),
							}
							params = append(params, &ast.Parameter{
								ID:        paramId,
								ParamType: paramType,
								Optional:  false,
								Position:  paramStartPos,
								EndPos:    p.currentPos(),
							})
						}
					} else {
						// Regular parameter
						param, err := p.parseParameter()
						if err != nil {
							return nil, err
						}
						params = append(params, param)
					}

					p.skipWhitespaceAndComments()
					if p.match(",") {
						p.advance()
						p.skipWhitespaceAndComments()
					} else if !p.match(")") {
						return nil, fmt.Errorf("expected ',' or ')' in parameter list at %s", p.currentPos())
					}
				}

				// Validate getter/setter parameter counts
				if isGetter && len(params) > 0 {
					return nil, fmt.Errorf("getter should not have parameters at %s", p.currentPos())
				}
				if isSetter && len(params) != 1 {
					return nil, fmt.Errorf("setter must have exactly one parameter at %s", p.currentPos())
				}

				if !p.match(")") {
					return nil, fmt.Errorf("expected ')' after parameters at %s", p.currentPos())
				}
				p.advance()
				p.skipWhitespaceAndComments()

				// Parse return type annotation if present (: Type)
				if p.match(":") {
					p.advance() // consume ':'
					p.skipWhitespaceAndComments()
					// Skip the return type annotation
					_, err = p.parseTypeAnnotation()
					if err != nil {
						return nil, err
					}
					p.skipWhitespaceAndComments()
				}

				// Parse function body
				if !p.match("{") {
					return nil, fmt.Errorf("expected '{' for method body")
				}

				body, err := p.parseBlockStatement()
				if err != nil {
					return nil, err
				}

				// Create a function expression (getters/setters are treated as regular functions for now)
				value = &ast.ArrowFunctionExpression{
					Params:   params,
					Body:     body,
					Async:    isAsync,
					Position: propStartPos,
					EndPos:   p.currentPos(),
				}
			} else if isAsync || isGetter || isSetter {
				// If we saw 'async', 'get', or 'set' but no '(', it's an error
				return nil, fmt.Errorf("expected '(' after modifier keyword in method shorthand at %s", p.currentPos())
			} else if p.match(":") {
				// Regular property: key: value
				p.advance() // consume ":"
				p.skipWhitespaceAndComments()

				value, err = p.parseAssignmentExpression()
				if err != nil {
					return nil, err
				}
			} else {
				// Shorthand property: {key} means {key: key}
				// The key must be an identifier for this to work
				if ident, ok := key.(*ast.Identifier); ok {
					value = ident
				} else {
					return nil, fmt.Errorf("shorthand property must be an identifier at %s", p.currentPos())
				}
			}

			prop := &ast.Property{
				Key:      key,
				Value:    value,
				Position: propStartPos,
				EndPos:   p.currentPos(),
			}
			properties = append(properties, prop)
		}

		p.skipWhitespaceAndComments()
		if p.match(",") {
			p.advance()
			p.skipWhitespaceAndComments()
			// Allow trailing comma
			if p.match("}") {
				break
			}
		} else if !p.match("}") {
			return nil, fmt.Errorf("expected ',' or '}' in object literal at %s", p.currentPos())
		}
	}

	if !p.match("}") {
		return nil, fmt.Errorf("expected '}' to close object literal at %s", p.currentPos())
	}
	p.advance()

	return &ast.ObjectExpression{
		Properties: properties,
		Position:   startPos,
		EndPos:     p.currentPos(),
	}, nil
}

// parseArrowFunction parses an arrow function expression
func (p *parser) parseArrowFunction() (*ast.ArrowFunctionExpression, error) {
	startPos := p.currentPos()

	var params []*ast.Parameter
	isAsync := false

	// Check for async keyword
	if p.matchKeyword("async") {
		isAsync = true
		p.advanceWord()
		p.skipWhitespaceAndComments()
	}

	// Check for generic type parameters <T, U>
	if p.match("<") {
		// Try to parse type parameters
		savedPos := p.pos
		p.advance()
		p.skipWhitespaceAndComments()

		// Simple heuristic: if we see identifier followed by extends, comma, or >
		// then it's likely a type parameter
		if p.matchIdentifier() {
			// Skip type parameters for now - just consume them
			depth := 1
			for depth > 0 && !p.isAtEnd() {
				if p.match("<") {
					depth++
					p.advance()
				} else if p.match(">") {
					depth--
					p.advance()
				} else {
					p.advance()
				}
			}
			p.skipWhitespaceAndComments()
		} else {
			// Not type parameters, restore position
			p.pos = savedPos
		}
	}

	// Parse parameters
	if p.match("(") {
		p.advance()
		p.skipWhitespaceAndComments()

		// Parse parameter list
		iterations := 0
		for !p.match(")") && !p.isAtEnd() && iterations < maxParserIterations {
			iterations++
			p.skipWhitespaceAndComments()

			// Handle object destructuring - extract individual names
			if p.match("{") || p.match("[") {
				isRest := false
				startPos := p.currentPos()
				openChar := p.source[p.pos]
				closeChar := byte('}')
				isObjectPattern := openChar == '{'
				if openChar == '[' {
					closeChar = ']'
				}

				p.advance() // consume opening { or [
				p.skipWhitespaceAndComments()

				// Extract parameter names from the destructuring pattern
				var extractedNames []string
				depth := 1
				currentName := ""

				for depth > 0 && !p.isAtEnd() {
					ch := p.source[p.pos]

					if ch == openChar {
						depth++
						p.advance()
					} else if ch == closeChar {
						depth--
						if depth == 0 {
							// Add current name if exists
							if currentName != "" {
								extractedNames = append(extractedNames, strings.TrimSpace(currentName))
								currentName = ""
							}
						}
						p.advance()
					} else if ch == ',' && depth == 1 {
						// End of one binding
						if currentName != "" {
							extractedNames = append(extractedNames, strings.TrimSpace(currentName))
							currentName = ""
						}
						p.advance()
						p.skipWhitespaceAndComments()
					} else if ch == ':' && isObjectPattern && depth == 1 {
						// In object pattern, skip the rename part (e.g., {oldName: newName})
						// We want to capture 'newName', not 'oldName'
						currentName = ""
						p.advance()
						p.skipWhitespaceAndComments()
					} else if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$' ||
						(currentName != "" && ch >= '0' && ch <= '9') {
						currentName += string(ch)
						p.advance()
					} else if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' {
						p.skipWhitespaceAndComments()
					} else {
						// Other characters (like =, ..., etc.), skip
						p.advance()
					}
				}

				p.skipWhitespaceAndComments()

				// Parse type annotation if present
				var paramType ast.TypeNode
				var err error
				if p.match(":") {
					p.advance()
					p.skipWhitespaceAndComments()
					paramType, err = p.parseTypeAnnotation()
					if err != nil {
						return nil, err
					}
					p.skipWhitespaceAndComments()
				}

				// Default value for a destructured parameter, e.g.
				// ({ a = 0 }: Options = {}).
				if p.match("=") {
					p.advance()
					p.skipWhitespaceAndComments()
					if _, err = p.parseAssignmentExpression(); err != nil {
						return nil, err
					}
					p.skipWhitespaceAndComments()
				}

				// Create a parameter for each extracted name
				if len(extractedNames) > 0 {
					for _, name := range extractedNames {
						if name != "" {
							paramId := &ast.Identifier{
								Name:     name,
								Position: startPos,
								EndPos:   p.currentPos(),
							}
							params = append(params, &ast.Parameter{
								ID:        paramId,
								ParamType: paramType,
								Optional:  false,
								Rest:      isRest,
								Position:  startPos,
								EndPos:    p.currentPos(),
							})
						}
					}
				} else {
					// Fallback: create placeholder if no names were extracted
					paramId := &ast.Identifier{
						Name:     "destructured_param",
						Position: startPos,
						EndPos:   p.currentPos(),
					}
					params = append(params, &ast.Parameter{
						ID:        paramId,
						ParamType: paramType,
						Optional:  false,
						Rest:      isRest,
						Position:  startPos,
						EndPos:    p.currentPos(),
					})
				}
				p.skipWhitespaceAndComments()
				if p.match(",") {
					p.advance()
					p.skipWhitespaceAndComments()
				}
				continue
			}

			// HACK: Handle array destructuring as a placeholder (e.g., [name, value])
			if p.match("[") {
				startPos := p.currentPos()
				p.advance()
				depth := 1
				for depth > 0 && !p.isAtEnd() {
					if p.match("[") {
						depth++
					} else if p.match("]") {
						depth--
					}
					p.advance()
				}
				param := &ast.Parameter{
					ID:       &ast.Identifier{Name: "destructured_array_param", Position: startPos, EndPos: p.currentPos()},
					Position: startPos,
					EndPos:   p.currentPos(),
				}
				params = append(params, param)
				p.skipWhitespaceAndComments()
				if p.match(",") {
					p.advance()
					p.skipWhitespaceAndComments()
				}
				continue
			}

			// Check for rest parameter
			isRest := false
			if p.match("...") {
				isRest = true
				p.advanceString(3)
				p.skipWhitespaceAndComments()
			}

			id, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}

			// Optional parameter marker: name?
			optional := false
			p.skipWhitespaceAndComments()
			if p.match("?") {
				optional = true
				p.advance()
				p.skipWhitespaceAndComments()
			}

			// Handle optional type annotation
			var paramType ast.TypeNode
			if p.match(":") {
				p.advance() // consume ':'
				p.skipWhitespaceAndComments()

				// Parse type annotation using the full parser
				paramType, err = p.parseTypeAnnotationFull()
				if err != nil {
					return nil, err
				}
			}

			p.skipWhitespaceAndComments()

			// Handle default value
			var defaultValue ast.Expression
			if p.match("=") {
				p.advance()
				p.skipWhitespaceAndComments()
				// Parse and store default value in AST
				defaultValue, err = p.parseAssignmentExpression()
				if err != nil {
					return nil, err
				}
				p.skipWhitespaceAndComments()
			}

			param := &ast.Parameter{
				ID:        id,
				ParamType: paramType,
				Optional:  optional || defaultValue != nil,
				Rest:      isRest,
				Default:   defaultValue,
				Position:  id.Pos(),
				EndPos:    p.currentPos(),
			}

			params = append(params, param)

			p.skipWhitespaceAndComments()
			if p.match(",") {
				p.advance()
				p.skipWhitespaceAndComments()
			}
		}

		if !p.match(")") {
			return nil, fmt.Errorf("expected ')' after arrow function parameters")
		}
		p.advance()
	} else if p.matchIdentifier() {
		// Single parameter without parentheses
		id, err := p.parseIdentifier()
		if err != nil {
			return nil, err
		}

		param := &ast.Parameter{
			ID:       id,
			Position: id.Pos(),
			EndPos:   id.End(),
		}

		params = append(params, param)
	}

	p.skipWhitespaceAndComments()

	// Check for return type annotation (: Type)
	var returnType ast.TypeNode
	if p.match(":") {
		p.advance()
		p.skipWhitespaceAndComments()
		// Parse the return type annotation
		rt, err := p.parseTypeAnnotationFull()
		if err != nil {
			return nil, err
		}
		returnType = rt
		p.skipWhitespaceAndComments()
	}

	// Expect =>
	if !p.match("=") || p.peek(1) != ">" {
		return nil, fmt.Errorf("expected '=>' in arrow function")
	}
	p.advance() // =
	p.advance() // >
	p.skipWhitespaceAndComments()

	// Parse body (can be expression or block)
	var body ast.Node
	var err error

	if p.match("{") {
		// Block body
		body, err = p.parseBlockStatement()
		if err != nil {
			return nil, err
		}
	} else {
		// Expression body
		expr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		body = expr
	}

	return &ast.ArrowFunctionExpression{
		Params:     params,
		Body:       body,
		ReturnType: returnType,
		Async:      isAsync,
		Position:   startPos,
		EndPos:     p.currentPos(),
	}, nil
}

// parseTypeAnnotation parses a TypeScript type annotation
func (p *parser) parseTypeAnnotation() (ast.TypeNode, error) {
	return p.parseTypeAnnotationFull()
}

// parseTypePrimaryNode parses a single type (without unions/intersections)
func (p *parser) parseTypePrimaryNode() (ast.TypeNode, error) {
	startPos := p.currentPos()
	var result ast.TypeNode

	// Parse object types (e.g., { prop: Type })
	if p.match("{") {
		// For now, just skip the object type and return a placeholder
		p.advance()
		depth := 1
		iterations := 0
		for depth > 0 && !p.isAtEnd() && iterations < maxParserIterations {
			iterations++
			ch := p.source[p.pos]
			if debugParserEnabled {
				fmt.Printf("parseTypePrimaryNode: pos=%d ch='%c' depth=%d\n", p.pos, ch, depth)
			}
			if p.match("{") {
				depth++
				p.advance()
			} else if p.match("}") {
				depth--
				p.advance()
				if depth == 0 {
					break
				}
			} else {
				p.advance()
			}
		}
		if debugParserEnabled {
			fmt.Printf("parseTypePrimaryNode: DONE pos=%d\n", p.pos)
		}
		result = &ast.TypeReference{
			Name:     "{ ... }", // Placeholder for object type
			Position: startPos,
			EndPos:   p.currentPos(),
		}
	} else if p.matchString() {
		// Parse string literal types (e.g., 'id' | 'name')
		str := p.advanceStringLiteral()
		result = &ast.TypeReference{
			Name:     str, // Store the full string literal with quotes
			Position: startPos,
			EndPos:   p.currentPos(),
		}
	} else if p.matchNumber() {
		num := p.advanceNumber()
		result = &ast.TypeReference{
			Name:     num,
			Position: startPos,
			EndPos:   p.currentPos(),
		}
	} else if p.matchIdentifier() {
		// Parse simple type reference (e.g., string, number, MyType)
		typeName := p.advanceWord()

		// Namespace-qualified type name: Intl.NumberFormatOptions,
		// NodeJS.Timeout, Foo.Bar.Baz.
		p.skipWhitespaceAndComments()
		for p.match(".") {
			p.advance()
			p.skipWhitespaceAndComments()
			qualifier, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}
			typeName += "." + qualifier.Name
			p.skipWhitespaceAndComments()
		}

		// Special handling for 'infer' keyword
		if typeName == "infer" {
			p.skipWhitespaceAndComments()
			if p.matchIdentifier() {
				inferStart := p.currentPos()
				inferredId, err := p.parseIdentifier()
				if err != nil {
					return nil, err
				}
				return &ast.InferType{
					TypeParameter: inferredId,
					Position:      startPos,
					EndPos:        inferStart,
				}, nil
			}
		}

		// Check for generic type arguments
		var typeArguments []ast.TypeNode
		p.skipWhitespaceAndComments()
		if p.match("<") {
			p.advance()
			p.skipWhitespaceAndComments()
			for {
				typeArg, err := p.parseTypeAnnotation()
				if err != nil {
					return nil, err
				}
				typeArguments = append(typeArguments, typeArg)
				p.skipWhitespaceAndComments()
				if p.match(",") {
					p.advance()
					p.skipWhitespaceAndComments()
				} else {
					break
				}
			}
			p.skipWhitespaceAndComments()
			if !p.match(">") {
				return nil, fmt.Errorf("expected '>' after type arguments")
			}
			p.advance()
		}

		result = &ast.TypeReference{
			Name:          typeName,
			TypeArguments: typeArguments,
			Position:      startPos,
			EndPos:        p.currentPos(),
		}
	} else {
		return nil, fmt.Errorf("expected type annotation at %s", p.currentPos())
	}

	return result, nil
}

// parseTypeAnnotationPrimary parses a primary type (identifier, literal, etc.)
// parseTypeQueryName parses only an entity name in `typeof X.Y.Z`; it must
// not consume `>`/`?`/`|` as expression operators.
func (p *parser) parseTypeQueryName() (ast.Expression, error) {
	startPos := p.currentPos()
	var left ast.Expression

	if p.matchKeyword("this") {
		p.advanceString(4)
		left = &ast.ThisExpression{Position: startPos, EndPos: p.currentPos()}
	} else {
		if !p.matchIdentifier() {
			return nil, fmt.Errorf("expected identifier after typeof at %s", p.currentPos())
		}
		id, err := p.parseIdentifier()
		if err != nil {
			return nil, err
		}
		left = id
	}

	p.skipWhitespaceAndComments()
	for p.match(".") {
		p.advance()
		p.skipWhitespaceAndComments()
		prop, err := p.parseIdentifier()
		if err != nil {
			return nil, err
		}
		left = &ast.MemberExpression{
			Object:   left,
			Property: prop,
			Computed: false,
			Position: startPos,
			EndPos:   p.currentPos(),
		}
		p.skipWhitespaceAndComments()
	}

	return left, nil
}

func (p *parser) parseTypeAnnotationPrimary() (ast.TypeNode, error) {
	startPos := p.currentPos()

	// Constructor type: new (args) => Type
	if p.matchKeyword("new") {
		p.advanceWord()
		p.skipWhitespaceAndComments()

		// Generic type parameters
		var typeParams []ast.TypeNode
		if p.match("<") {
			p.advance()
			// Skip generics for now
			depth := 1
			for depth > 0 && !p.isAtEnd() {
				if p.match("<") {
					depth++
				} else if p.match(">") {
					depth--
				}
				p.advance()
			}
			p.skipWhitespaceAndComments()
		}

		if !p.match("(") {
			return nil, fmt.Errorf("expected '(' after new in constructor type")
		}
		p.advance()

		// Parse parameters
		// Skip parameters for now
		depth := 1
		for depth > 0 && !p.isAtEnd() {
			if p.match("(") {
				depth++
			} else if p.match(")") {
				depth--
			}
			p.advance()
		}
		p.skipWhitespaceAndComments()

		if !p.match("=") || p.peek(1) != ">" {
			return nil, fmt.Errorf("expected '=>' in constructor type")
		}
		p.advanceString(2)
		p.skipWhitespaceAndComments()

		returnType, err := p.parseTypeAnnotationFull()
		if err != nil {
			return nil, err
		}

		return &ast.FunctionType{
			IsConstructor:  true,
			Return:         returnType,
			TypeParameters: typeParams,
			Position:       startPos,
			EndPos:         p.currentPos(),
		}, nil
	}

	// Template literal type `prefix${T}suffix`
	if p.match("`") {
		return p.parseTemplateLiteralType()
	}

	// Mapped type or object type { [K in T]: U } or { key: Type }
	if p.match("{") {
		savedPos := p.pos
		p.advance()
		p.skipWhitespaceAndComments()

		// Check for mapped type modifiers: -readonly, +readonly, -?, +?
		// These appear AFTER { and BEFORE [
		if p.match("-") || p.match("+") {
			p.advance() // consume - or +
			p.skipWhitespaceAndComments()
			if p.matchKeyword("readonly") {
				p.advanceWord()
			} else if p.match("?") {
				p.advance()
			}
			p.skipWhitespaceAndComments()
		} else if p.matchKeyword("readonly") {
			p.advanceWord()
			p.skipWhitespaceAndComments()
		}

		// Check if this is a mapped type: must have [
		if p.match("[") {
			p.advance()
			p.skipWhitespaceAndComments()

			// Must have identifier for type parameter
			if p.matchIdentifier() {
				typeParam, err := p.parseIdentifier()
				if err != nil {
					return nil, err
				}

				p.skipWhitespaceAndComments()
				// Must have "in" keyword
				if p.match("in") {
					p.advanceString(2)
					p.skipWhitespaceAndComments()

					// This is definitely a mapped type
					constraint, err := p.parseTypeAnnotationFull()
					if err != nil {
						return nil, err
					}

					p.skipWhitespaceAndComments()
					if !p.match("]") {
						return nil, fmt.Errorf("expected ']' in mapped type")
					}
					p.advance()
					p.skipWhitespaceAndComments()

					// Check for optional modifier ? after ]
					optional := false
					if p.match("?") {
						optional = true
						p.advance()
						p.skipWhitespaceAndComments()
					}

					// Must have :
					if !p.match(":") {
						return nil, fmt.Errorf("expected ':' in mapped type")
					}
					p.advance()
					p.skipWhitespaceAndComments()

					// Parse the mapped type
					mappedType, err := p.parseTypeAnnotationFull()
					if err != nil {
						return nil, err
					}

					p.skipWhitespaceAndComments()

					// Check for semicolon (optional)
					if p.match(";") {
						p.advance()
						p.skipWhitespaceAndComments()
					}

					// Must have closing }
					if !p.match("}") {
						return nil, fmt.Errorf("expected '}' in mapped type")
					}
					p.advance()

					return &ast.MappedType{
						TypeParameter: typeParam,
						Constraint:    constraint,
						MappedType:    mappedType,
						Optional:      optional,
						Position:      startPos,
						EndPos:        p.currentPos(),
					}, nil
				}
			}
		}

		// Not a mapped type, restore and parse as object type
		p.pos = savedPos
		return p.parseObjectTypeLiteral()
	}

	// String literal type ('foo')
	if p.matchString() {
		str, err := p.parseStringLiteral()
		if err != nil {
			return nil, err
		}
		return &ast.LiteralType{
			Value:    str,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Number literal type (42)
	if p.matchNumber() {
		num := p.advanceNumber()
		return &ast.LiteralType{
			Value:    num,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// keyof operator
	if p.match("keyof") {
		p.advanceString(5)
		p.skipWhitespaceAndComments()

		operand, err := p.parseTypeAnnotationPrimary()
		if err != nil {
			return nil, err
		}

		// Keep simple `keyof T` on the existing permissive TypeReference path;
		// arbitrary operands (especially `keyof typeof X`) need a TypeOperator.
		if typeRef, ok := operand.(*ast.TypeReference); ok {
			return &ast.TypeReference{
				Name:     "keyof " + typeRef.Name,
				Position: startPos,
				EndPos:   p.currentPos(),
			}, nil
		}
		return &ast.TypeOperator{
			Operator: "keyof",
			Target:   operand,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// readonly operator
	if p.match("readonly") {
		startPos := p.currentPos()
		p.advanceString(8)
		p.skipWhitespaceAndComments()

		operand, err := p.parseTypeAnnotationPrimary()
		if err != nil {
			return nil, err
		}

		return &ast.TypeReference{
			Name:          "readonly",
			TypeArguments: []ast.TypeNode{operand},
			Position:      startPos,
			EndPos:        p.currentPos(),
		}, nil
	}

	// unique keyword (for unique symbol)
	if p.matchKeyword("unique") {
		p.advanceWord()
		p.skipWhitespaceAndComments()
		// Expect symbol after unique
		if p.matchKeyword("symbol") {
			p.advanceWord()
			return &ast.TypeReference{
				Name:     "unique symbol",
				Position: startPos,
				EndPos:   p.currentPos(),
			}, nil
		}
	}

	// Type query: typeof expr
	if p.matchKeyword("typeof") {
		p.advanceWord() // consume typeof
		p.skipWhitespaceAndComments()

		expr, err := p.parseTypeQueryName()
		if err != nil {
			return nil, err
		}

		return &ast.TypeQuery{
			ExprName: expr,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Primitive types
	if p.matchKeyword("string", "number", "boolean", "any", "void", "null", "undefined", "never", "unknown", "object", "symbol", "bigint", "const") {
		typeName := p.advanceWord()
		return &ast.TypeReference{
			Name:     typeName,
			Position: startPos,
			EndPos:   p.currentPos(),
		}, nil
	}

	// Identifier or generic type
	if p.matchIdentifier() {
		return p.parseTypePrimaryNode()
	}

	// Function type or parenthesized type
	if p.match("(") {
		savedPos := p.pos
		p.advance()
		p.skipWhitespaceAndComments()

		// Check if it's a function type () => Type or (param: Type) => Type
		// vs parenthesized type (Type)
		isFunctionType := false

		// Empty params () => ...
		if p.match(")") {
			p.advance()
			p.skipWhitespaceAndComments()
			if p.match("=") && p.peek(1) == ">" {
				isFunctionType = true
				p.pos = savedPos // Reset to start
			}
		} else {
			// Check for rest parameters (...args)
			if p.match(".") && p.peek(1) == "." && p.peek(2) == "." {
				isFunctionType = true
				p.pos = savedPos // Reset to start
			} else if p.matchIdentifier() {
				// Check for parameter with type annotation
				p.advanceWord()
				p.skipWhitespaceAndComments()
				if p.match(":") || p.match("?") || p.match(",") {
					// Looks like function parameters
					isFunctionType = true
				}
				p.pos = savedPos // Reset to start
			} else {
				p.pos = savedPos // Reset to start
			}
		}

		if isFunctionType {
			// Parse as function type: (param1: Type1, param2: Type2) => ReturnType
			p.advance() // consume (
			p.skipWhitespaceAndComments()

			// Parse parameters
			var params []*ast.Parameter
			for !p.match(")") && !p.isAtEnd() {
				paramStart := p.currentPos()

				// Check for rest parameter
				isRest := false
				if p.match(".") && p.peek(1) == "." && p.peek(2) == "." {
					p.advanceString(3)
					p.skipWhitespaceAndComments()
					isRest = true
				}

				// Parse parameter name
				paramName, err := p.parseIdentifier()
				if err != nil {
					return nil, err
				}

				p.skipWhitespaceAndComments()

				// Check for optional marker
				optional := false
				if p.match("?") {
					optional = true
					p.advance()
					p.skipWhitespaceAndComments()
				}

				// Parse type annotation
				var paramType ast.TypeNode
				if p.match(":") {
					p.advance()
					p.skipWhitespaceAndComments()
					paramType, err = p.parseTypeAnnotationFull()
					if err != nil {
						return nil, err
					}
				}

				params = append(params, &ast.Parameter{
					ID:        paramName,
					ParamType: paramType,
					Optional:  optional,
					Rest:      isRest,
					Position:  paramStart,
					EndPos:    p.currentPos(),
				})

				p.skipWhitespaceAndComments()
				if p.match(",") {
					p.advance()
					p.skipWhitespaceAndComments()
				}
			}

			if !p.match(")") {
				return nil, fmt.Errorf("expected ')' after function parameters")
			}
			p.advance()
			p.skipWhitespaceAndComments()

			// Expect =>
			if !p.match("=") || p.peek(1) != ">" {
				return nil, fmt.Errorf("expected '=>' in function type")
			}
			p.advanceString(2)
			p.skipWhitespaceAndComments()

			// Parse return type
			returnType, err := p.parseTypeAnnotationFull()
			if err != nil {
				return nil, err
			}

			return &ast.FunctionType{
				Params:   params,
				Return:   returnType,
				Position: startPos,
				EndPos:   p.currentPos(),
			}, nil
		}

		// Parenthesized type (Type) - parse as primary to avoid recursion
		// Advance past the '(' before parsing the inner type
		p.advance()
		p.skipWhitespaceAndComments()

		innerType, err := p.parseTypeAnnotationFull()
		if err != nil {
			return nil, err
		}

		p.skipWhitespaceAndComments()
		if !p.match(")") {
			return nil, fmt.Errorf("expected ')' after type")
		}
		p.advance()

		return innerType, nil
	}

	// Tuple type [T1, T2]
	if p.match("[") {
		p.advance()
		p.skipWhitespaceAndComments()
		var elements []ast.TypeNode
		var optionalElements []bool
		for !p.match("]") && !p.isAtEnd() {
			if p.match("...") {
				restStartPos := p.currentPos()
				p.advanceString(3)
				p.skipWhitespaceAndComments()
				// Labeled rest tuple element: [...rest: T[]].
				if p.matchIdentifier() {
					saved := p.saveState()
					p.advanceWord()
					p.skipWhitespaceAndComments()
					if p.match(":") {
						p.advance()
						p.skipWhitespaceAndComments()
					} else {
						p.restoreState(saved)
					}
				}
				// Parse the array type after ...
				elem, err := p.parseTypeAnnotationFull()
				if err != nil {
					return nil, err
				}
				// Wrap in a RestType
				restElem := &ast.RestType{
					TypeAnnotation: elem,
					Position:       restStartPos,
					EndPos:         elem.End(),
				}
				elements = append(elements, restElem)
				optionalElements = append(optionalElements, false)
			} else {
				// Labeled tuple elements: [name: T], [name?: T]. Labels are
				// documentation and don't change the element type.
				labelOptional := false
				if p.matchIdentifier() {
					saved := p.saveState()
					p.advanceWord()
					p.skipWhitespaceAndComments()
					if p.match("?") {
						labelOptional = true
						p.advance()
						p.skipWhitespaceAndComments()
					}
					if p.match(":") {
						p.advance()
						p.skipWhitespaceAndComments()
					} else {
						labelOptional = false
						p.restoreState(saved)
					}
				}

				elem, err := p.parseTypeAnnotationFull()
				if err != nil {
					return nil, err
				}
				optional := labelOptional
				p.skipWhitespaceAndComments()
				if p.match("?") {
					optional = true
					p.advance()
				}
				elements = append(elements, elem)
				optionalElements = append(optionalElements, optional)
			}
			p.skipWhitespaceAndComments()
			if p.match(",") {
				p.advance()
				p.skipWhitespaceAndComments()
				// Allow a trailing comma.
				if p.match("]") {
					break
				}
			}
		}
		if !p.match("]") {
			return nil, fmt.Errorf("expected ']' in tuple type")
		}
		p.advance()
		return &ast.TupleType{
			Elements:         elements,
			OptionalElements: optionalElements,
			Position:         startPos,
			EndPos:           p.currentPos(),
		}, nil
	}

	// Template literal type `prefix${T}suffix`
	if p.match("`") {
		return p.parseTemplateLiteralType()
	}

	return nil, fmt.Errorf("expected type annotation at %s", p.currentPos())
}

// parseTemplateLiteralType parses a template literal type `prefix${T}suffix`
func (p *parser) parseTemplateLiteralType() (ast.TypeNode, error) {
	startPos := p.currentPos()

	if !p.match("`") {
		return nil, fmt.Errorf("expected '`' at start of template literal type")
	}
	p.advance()

	var parts []string
	var types []ast.TypeNode
	currentPart := ""

	iterations := 0
	for !p.match("`") && !p.isAtEnd() && iterations < maxParserIterations {
		iterations++
		if p.match("$") && p.peek(1) == "{" {
			// Save current part
			parts = append(parts, currentPart)
			currentPart = ""

			// Skip ${
			p.advance()
			p.advance()
			p.skipWhitespaceAndComments()

			// Parse type
			typ, err := p.parseTypeAnnotationFull()
			if err != nil {
				return nil, err
			}
			types = append(types, typ)

			p.skipWhitespaceAndComments()
			if !p.match("}") {
				return nil, fmt.Errorf("expected '}' in template literal type")
			}
			p.advance()
		} else {
			currentPart += string(p.current())
			p.advance()
		}
	}

	// Add final part
	parts = append(parts, currentPart)

	if !p.match("`") {
		return nil, fmt.Errorf("expected '`' at end of template literal type")
	}
	p.advance()

	return &ast.TemplateLiteralType{
		Parts:    parts,
		Types:    types,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

// parseEnumDeclaration parses an enum declaration
func (p *parser) parseEnumDeclaration() (*ast.EnumDeclaration, error) {
	startPos := p.currentPos()

	p.consumeKeyword("enum")
	p.skipWhitespaceAndComments()

	name, err := p.parseIdentifier()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()
	if !p.match("{") {
		return nil, fmt.Errorf("expected '{' after enum name")
	}
	p.advance()
	p.skipWhitespaceAndComments()

	var members []*ast.EnumMember

	for !p.match("}") && !p.isAtEnd() {
		memberStart := p.currentPos()
		memberName, err := p.parseIdentifier()
		if err != nil {
			return nil, err
		}

		var value ast.Expression
		p.skipWhitespaceAndComments()
		if p.match("=") {
			p.advance()
			p.skipWhitespaceAndComments()
			value, err = p.parseExpression()
			if err != nil {
				return nil, err
			}
		}

		members = append(members, &ast.EnumMember{
			Name:     memberName,
			Value:    value,
			Position: memberStart,
			EndPos:   p.currentPos(),
		})

		p.skipWhitespaceAndComments()
		if p.match(",") {
			p.advance()
			p.skipWhitespaceAndComments()
		}
	}

	if !p.match("}") {
		return nil, fmt.Errorf("expected '}' after enum members")
	}
	p.advance()

	return &ast.EnumDeclaration{
		Name:     name,
		Members:  members,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

// parseClassDeclaration parses a class declaration
func (p *parser) parseClassDeclaration(isAbstract bool) (*ast.ClassDeclaration, error) {
	startPos := p.currentPos()

	// Consume 'class'
	p.advanceWord()
	p.skipWhitespaceAndComments()

	// Parse class name
	if !p.matchIdentifier() {
		return nil, fmt.Errorf("expected class name")
	}
	className, err := p.parseIdentifier()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	// Parse type parameters if present
	var typeParameters []ast.TypeNode
	if p.match("<") {
		var err error
		typeParameters, err = p.parseTypeParameters()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	// Parse extends clause if present
	var superClass *ast.Identifier
	if p.matchKeyword("extends") {
		p.advanceWord()
		p.skipWhitespaceAndComments()

		if !p.matchIdentifier() {
			return nil, fmt.Errorf("expected superclass name after 'extends'")
		}
		superClass, err = p.parseIdentifier()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	// Parse implements clause if present
	var implements []ast.TypeNode
	if p.matchKeyword("implements") {
		p.advanceWord()
		p.skipWhitespaceAndComments()

		for {
			implType, err := p.parseTypeAnnotationPrimary()
			if err != nil {
				return nil, err
			}
			implements = append(implements, implType)

			p.skipWhitespaceAndComments()
			if p.match(",") {
				p.advance()
				p.skipWhitespaceAndComments()
			} else {
				break
			}
		}
	}

	// Parse class body
	if !p.match("{") {
		return nil, fmt.Errorf("expected '{' after class name")
	}
	p.advance()
	p.skipWhitespaceAndComments()

	var members []ast.ClassMember

	iterations := 0
	for !p.match("}") && !p.isAtEnd() && iterations < maxParserIterations {
		iterations++
		member, err := p.parseClassMember()
		if err != nil {
			return nil, err
		}
		if member != nil {
			members = append(members, member)
		}
		p.skipWhitespaceAndComments()
	}

	if !p.match("}") {
		return nil, fmt.Errorf("expected '}' at end of class body")
	}
	p.advance()

	return &ast.ClassDeclaration{
		ID:             className,
		SuperClass:     superClass,
		Implements:     implements,
		Body:           members,
		TypeParameters: typeParameters,
		Abstract:       isAbstract,
		Position:       startPos,
		EndPos:         p.currentPos(),
	}, nil
}

// parseClassMember parses a class member (method or property)
func (p *parser) parseClassMember() (ast.ClassMember, error) {
	startPos := p.currentPos()
	p.skipWhitespaceAndComments()

	// Check for decorators
	for p.match("@") {
		p.advance() // consume @
		p.skipWhitespaceAndComments()
		// Parse decorator name
		if p.matchIdentifier() {
			p.advanceWord()
		}
		p.skipWhitespaceAndComments()
		// Parse decorator arguments if present
		if p.match("(") {
			depth := 1
			p.advance()
			for depth > 0 && !p.isAtEnd() {
				if p.match("(") {
					depth++
				} else if p.match(")") {
					depth--
				}
				p.advance()
			}
		}
		p.skipWhitespaceAndComments()
	}

	// Parse modifiers in loop to handle any order
	accessModifier := ""
	isStatic := false
	isReadonly := false
	isAbstract := false
	isAsync := false

	for {
		if p.matchKeyword("public", "private", "protected") {
			if accessModifier != "" {
				// Duplicate access modifier, ignore or error (ignoring for robustness)
			}
			accessModifier = p.advanceWord()
		} else if p.matchKeyword("static") {
			isStatic = true
			p.advanceWord()
		} else if p.matchKeyword("readonly") {
			isReadonly = true
			p.advanceWord()
		} else if p.matchKeyword("abstract") {
			isAbstract = true
			p.advanceWord()
		} else if p.matchKeyword("async") {
			isAsync = true
			p.advanceWord()
		} else {
			break
		}
		p.skipWhitespaceAndComments()
	}

	// Parse member name
	if !p.matchIdentifier() {
		// Could be a semicolon or other token, skip it
		if p.match(";") {
			p.advance()
		}
		return nil, nil
	}

	memberName, err := p.parseIdentifier()
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	// Check for get/set accessors
	kind := "method"
	if (memberName.Name == "get" || memberName.Name == "set") && p.matchIdentifier() {
		kind = memberName.Name
		memberName, err = p.parseIdentifier()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	} else if memberName.Name == "constructor" {
		kind = "constructor"
	}

	// Check if it's a method (has parentheses) or property. Class methods may
	// declare type parameters: method<T extends U>(...)
	if p.match("<") {
		if _, err = p.parseTypeParameters(); err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}
	if p.match("(") {
		// It's a method
		return p.parseMethodDefinition(memberName, accessModifier, isStatic, isAsync, isAbstract, kind, startPos)
	} else {
		// It's a property
		// Abstract properties are also possible: abstract prop: Type;
		return p.parsePropertyDefinition(memberName, accessModifier, isStatic, isReadonly, startPos)
	}
}

// parseMethodDefinition parses a method definition
func (p *parser) parseMethodDefinition(name *ast.Identifier, accessModifier string, isStatic bool, isAsync bool, isAbstract bool, kind string, startPos ast.Position) (*ast.MethodDefinition, error) {
	// Parse parameters
	p.advance() // consume '('
	p.skipWhitespaceAndComments()

	var params []*ast.Parameter
	for !p.match(")") && !p.isAtEnd() {
		param, err := p.parseParameter()
		if err != nil {
			return nil, err
		}
		params = append(params, param)

		p.skipWhitespaceAndComments()
		if p.match(",") {
			p.advance()
			p.skipWhitespaceAndComments()
		}
	}

	if !p.match(")") {
		return nil, fmt.Errorf("expected ')' after parameters")
	}
	p.advance()
	p.skipWhitespaceAndComments()

	// Parse return type annotation if present
	var returnType ast.TypeNode
	if p.match(":") {
		p.advance()
		p.skipWhitespaceAndComments()
		// Parse return type properly using safe helper
		var err error
		returnType, err = p.parseReturnTypeAnnotation()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	// Parse method body
	var body *ast.BlockStatement
	var err error

	if isAbstract {
		// Abstract methods don't have a body, just a semicolon (optional)
		if p.match(";") {
			p.advance()
		}
		// No body for abstract methods
	} else {
		if !p.match("{") {
			return nil, fmt.Errorf("expected '{' for method body")
		}

		body, err = p.parseBlockStatement()
		if err != nil {
			return nil, err
		}
	}

	// Determine method kind
	if kind == "method" && name.Name == "constructor" {
		kind = "constructor"
	}

	funcExpr := &ast.FunctionExpression{
		ID:         name,
		Params:     params,
		ReturnType: returnType,
		Body:       body,
		Async:      isAsync,
		Position:   startPos,
		EndPos:     p.currentPos(),
	}

	return &ast.MethodDefinition{
		Key:            name,
		Value:          funcExpr,
		Kind:           kind,
		Static:         isStatic,
		Async:          isAsync,
		Abstract:       isAbstract,
		AccessModifier: accessModifier,
		Position:       startPos,
		EndPos:         p.currentPos(),
	}, nil
}

// parsePropertyDefinition parses a property definition
func (p *parser) parsePropertyDefinition(name *ast.Identifier, accessModifier string, isStatic bool, isReadonly bool, startPos ast.Position) (*ast.PropertyDefinition, error) {
	// Parse optional marker
	isOptional := false
	if p.match("?") {
		isOptional = true
		p.advance()
		p.skipWhitespaceAndComments()
	}

	// Parse type annotation if present
	var typeAnnotation ast.TypeNode
	if p.match(":") {
		p.advance()
		p.skipWhitespaceAndComments()
		var err error
		typeAnnotation, err = p.parseTypeAnnotation()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	// Parse initializer if present
	var initializer ast.Expression
	if p.match("=") {
		p.advance()
		p.skipWhitespaceAndComments()
		var err error
		initializer, err = p.parseExpression()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	// Optional semicolon
	if p.match(";") {
		p.advance()
	}

	return &ast.PropertyDefinition{
		Key:            name,
		Value:          initializer,
		TypeAnnotation: typeAnnotation,
		Static:         isStatic,
		Readonly:       isReadonly,
		Optional:       isOptional,
		AccessModifier: accessModifier,
		Position:       startPos,
		EndPos:         p.currentPos(),
	}, nil
}

// parseParameter parses a function parameter
func (p *parser) parseParameter() (*ast.Parameter, error) {
	startPos := p.currentPos()

	// Parse access modifiers (for constructor parameter properties)
	isPublic := false
	isPrivate := false
	isProtected := false
	isReadonly := false

	if p.match("public") {
		p.advanceString(6)
		isPublic = true
		p.skipWhitespaceAndComments()
	} else if p.match("private") {
		p.advanceString(7)
		isPrivate = true
		p.skipWhitespaceAndComments()
	} else if p.match("protected") {
		p.advanceString(9)
		isProtected = true
		p.skipWhitespaceAndComments()
	}

	// Parse readonly modifier
	if p.match("readonly") {
		p.advanceString(8)
		isReadonly = true
		p.skipWhitespaceAndComments()
	}

	isRest := false
	// Check for rest parameter: ...identifier
	if p.match("...") {
		p.advanceString(3)
		p.skipWhitespaceAndComments()
		isRest = true
	}

	var paramName *ast.Identifier
	var err error

	// Check for destructuring patterns
	if p.match("{") || p.match("[") {
		// Handle destructuring pattern - for now return placeholder
		// The actual extraction will happen in parseParameterList or parseArrowFunction
		// This function returns a single Parameter, so we return a placeholder
		// The proper handling requires returning multiple parameters which this function doesn't support
		openChar := p.source[p.pos]
		closeChar := byte('}')
		if openChar == '[' {
			closeChar = ']'
		}

		p.advance() // consume opening { or [
		depth := 1
		maxIter := 10000
		iter := 0

		for depth > 0 && !p.isAtEnd() && iter < maxIter {
			iter++

			// Skip strings to avoid confusion
			if p.source[p.pos] == '"' || p.source[p.pos] == '\'' || p.source[p.pos] == '`' {
				quote := p.source[p.pos]
				p.advance()
				for !p.isAtEnd() && p.source[p.pos] != quote {
					if p.source[p.pos] == '\\' {
						p.advance() // skip escape
						if !p.isAtEnd() {
							p.advance() // skip escaped char
						}
					} else {
						p.advance()
					}
				}
				if !p.isAtEnd() {
					p.advance() // consume closing quote
				}
				continue
			}

			if p.source[p.pos] == openChar {
				depth++
			} else if p.source[p.pos] == closeChar {
				depth--
			}
			p.advance()
		}

		// Create placeholder identifier
		paramName = &ast.Identifier{
			Name:     "destructured_param",
			Position: startPos,
			EndPos:   p.currentPos(),
		}
	} else {
		// Parse parameter name
		if !p.matchIdentifier() {
			return nil, fmt.Errorf("expected parameter name")
		}

		paramName, err = p.parseIdentifier()
		if err != nil {
			return nil, err
		}
	}

	p.skipWhitespaceAndComments()

	// Parse optional marker
	isOptional := false
	if p.match("?") {
		isOptional = true
		p.advance()
		p.skipWhitespaceAndComments()
	}

	// Parse type annotation if present
	var paramType ast.TypeNode
	if p.match(":") {
		p.advance()
		p.skipWhitespaceAndComments()
		paramType, err = p.parseTypeAnnotation()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	// Parse default value if present
	var defaultValue ast.Expression
	if p.match("=") {
		p.advance()
		p.skipWhitespaceAndComments()
		// Parse and store default value in AST
		defaultValue, err = p.parseAssignmentExpression()
		if err != nil {
			return nil, err
		}
		p.skipWhitespaceAndComments()
	}

	return &ast.Parameter{
		ID:        paramName,
		ParamType: paramType,
		Optional:  isOptional || defaultValue != nil,
		Rest:      isRest,
		Default:   defaultValue,
		Public:    isPublic,
		Private:   isPrivate,
		Protected: isProtected,
		Readonly:  isReadonly,
		Position:  startPos,
		EndPos:    p.currentPos(),
	}, nil
}

// parseNewExpression parses a new expression (new Class())
func (p *parser) parseNewExpression() (*ast.NewExpression, error) {
	startPos := p.currentPos()

	// Consume 'new'
	p.advanceWord()
	p.skipWhitespaceAndComments()

	// Parse the constructor (callee)
	// For new expressions, handle identifiers that may have generics like Map<number, string>
	var callee ast.Expression
	var err error
	if p.matchIdentifier() {
		callee, err = p.parseIdentifierWithGenerics()
	} else {
		callee, err = p.parsePrimaryExpression()
	}
	if err != nil {
		return nil, err
	}

	p.skipWhitespaceAndComments()

	// Parse arguments if present
	var arguments []ast.Expression
	if p.match("(") {
		p.advance()
		p.skipWhitespaceAndComments()

		for !p.match(")") && !p.isAtEnd() {
			arg, err := p.parseExpression()
			if err != nil {
				return nil, err
			}
			arguments = append(arguments, arg)

			p.skipWhitespaceAndComments()
			if p.match(",") {
				p.advance()
				p.skipWhitespaceAndComments()
			}
		}

		if !p.match(")") {
			return nil, fmt.Errorf("expected ')' after arguments")
		}
		p.advance()
	}

	return &ast.NewExpression{
		Callee:    callee,
		Arguments: arguments,
		Position:  startPos,
		EndPos:    p.currentPos(),
	}, nil
}

// parseObjectTypeLiteral parses an object type literal like { name: string; age?: number }
func (p *parser) parseObjectTypeLiteral() (ast.TypeNode, error) {
	startPos := p.currentPos()

	if !p.match("{") {
		return nil, fmt.Errorf("expected '{' for object type literal")
	}
	p.advance()
	p.skipWhitespaceAndComments()

	var members []ast.TypeMember
	for !p.match("}") && !p.isAtEnd() {
		p.skipWhitespaceAndComments() // Skip whitespace at the start of each iteration

		if p.match("}") {
			break // Exit if we've reached the closing brace
		}

		memberStart := p.currentPos()

		// Check for readonly modifiers: -readonly, +readonly, readonly
		readonly := false
		if p.match("-") && p.peekWord() == "readonly" {
			// -readonly modifier
			p.advance()     // consume -
			p.advanceWord() // consume readonly
			p.skipWhitespaceAndComments()
			readonly = false // -readonly means not readonly
		} else if p.match("+") && p.peekWord() == "readonly" {
			// +readonly modifier
			p.advance()     // consume +
			p.advanceWord() // consume readonly
			p.skipWhitespaceAndComments()
			readonly = true
		} else if p.matchKeyword("readonly") {
			readonly = true
			p.advanceWord()
			p.skipWhitespaceAndComments()
		}

		// Check if this is a mapped type or index signature: [P in keyof T] or [key: string]: Type
		if p.match("[") {
			startPos := p.currentPos()
			p.advance() // consume [
			p.skipWhitespaceAndComments()

			// Parse identifier
			id, err := p.parseIdentifier()
			if err != nil {
				return nil, err
			}
			p.skipWhitespaceAndComments()

			// Check for 'in' (mapped type) or ':' (index signature)
			if p.matchKeyword("in") {
				// Mapped type - skip for now as it's handled elsewhere or complex
				// We need to consume until ]
				depth := 1
				for depth > 0 && !p.isAtEnd() {
					if p.match("[") {
						depth++
					} else if p.match("]") {
						depth--
					}
					p.advance()
				}
				// Skip rest of mapped type
				p.skipWhitespaceAndComments()
				if p.match("-") || p.match("+") {
					p.advance()
					if p.match("?") {
						p.advance()
					}
				}
				if p.match("?") {
					p.advance()
				}
				if p.match(":") {
					p.advance()
					p.skipTypeAnnotation()
				}
				if p.match(";") || p.match(",") {
					p.advance()
				}
				continue
			} else if p.match(":") {
				// Index signature: [key: string]: Type
				p.advance() // consume :
				p.skipWhitespaceAndComments()

				keyType, err := p.parseTypeAnnotationFull()
				if err != nil {
					return nil, err
				}

				p.skipWhitespaceAndComments()
				if !p.match("]") {
					return nil, fmt.Errorf("expected ']' in index signature")
				}
				p.advance() // consume ]
				p.skipWhitespaceAndComments()

				if !p.match(":") {
					return nil, fmt.Errorf("expected ':' after index signature")
				}
				p.advance() // consume :
				p.skipWhitespaceAndComments()

				valueType, err := p.parseTypeAnnotationFull()
				if err != nil {
					return nil, err
				}

				members = append(members, &ast.IndexSignature{
					KeyName:   id.Name,
					KeyType:   keyType,
					ValueType: valueType,
					Readonly:  readonly,
					Position:  startPos,
					EndPos:    p.currentPos(),
				})

				p.skipWhitespaceAndComments()
				if p.match(";") || p.match(",") {
					p.advance()
				}
				continue
			} else {
				return nil, fmt.Errorf("expected 'in' or ':' in indexer")
			}
		}

		var key *ast.Identifier
		if p.matchString() {
			str, err := p.parseStringLiteral()
			if err != nil {
				return nil, err
			}
			key = &ast.Identifier{
				Name:     str,
				Position: memberStart,
				EndPos:   p.currentPos(),
			}
		} else {
			var err error
			key, err = p.parseIdentifier()
			if err != nil {
				return nil, err
			}
		}

		p.skipWhitespaceAndComments()

		// Check for optional marker
		optional := false
		if p.match("?") {
			optional = true
			p.advance()
			p.skipWhitespaceAndComments()
		}

		// Method shorthand in object types: { method(): void; other(x: number): string }.
		if p.match("(") {
			params, err := p.parseCallParameters()
			if err != nil {
				return nil, err
			}
			p.skipWhitespaceAndComments()

			var returnType ast.TypeNode
			if p.match(":") {
				p.advance()
				p.skipWhitespaceAndComments()
				returnType, err = p.parseTypeAnnotationFull()
				if err != nil {
					return nil, err
				}
			} else {
				returnType = &ast.TypeReference{Name: "any"}
			}

			paramPtrs := make([]*ast.Parameter, len(params))
			for i := range params {
				paramPtrs[i] = &params[i]
			}
			funcType := &ast.FunctionType{
				Params:   paramPtrs,
				Return:   returnType,
				Position: memberStart,
				EndPos:   p.currentPos(),
			}
			members = append(members, ast.InterfaceProperty{
				Key:      key,
				Value:    funcType,
				Optional: optional,
				Readonly: readonly,
				Position: memberStart,
				EndPos:   p.currentPos(),
			})

			p.skipWhitespaceAndComments()
			if p.match(";") || p.match(",") {
				p.advance()
				p.skipWhitespaceAndComments()
			}
			continue
		}

		// Expect colon
		if !p.match(":") {
			return nil, fmt.Errorf("expected ':' after property name in object type")
		}
		p.advance()
		p.skipWhitespaceAndComments()

		// Parse property type
		valueType, err := p.parseTypeAnnotationFull()
		if err != nil {
			return nil, err
		}

		members = append(members, ast.InterfaceProperty{
			Key:      key,
			Value:    valueType,
			Optional: optional,
			Readonly: readonly,
			Position: memberStart,
			EndPos:   p.currentPos(),
		})

		p.skipWhitespaceAndComments()

		// Optional semicolon or comma separator
		if p.match(";") || p.match(",") {
			p.advance()
			p.skipWhitespaceAndComments()
		}
	}

	if !p.match("}") {
		return nil, fmt.Errorf("expected '}' to close object type literal")
	}
	p.advance()

	return &ast.ObjectTypeLiteral{
		Members:  members,
		Position: startPos,
		EndPos:   p.currentPos(),
	}, nil
}

// extractCompilerDirectives extracts TypeScript compiler directives from comments
// These are special comments like // @filename: file.ts or // @allowJs: true
// For multi-file tests, it splits the source into virtual files
func (p *parser) extractCompilerDirectives() {
	lines := strings.Split(p.source, "\n")

	currentFile := ""
	currentContent := []string{}
	hasFilenameDirective := false
	cleanedLines := []string{} // Lines without compiler directives

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Check for compiler directive comments
		if strings.HasPrefix(trimmed, "// @") {
			// Extract directive name and value
			directive := strings.TrimPrefix(trimmed, "// @")
			parts := strings.SplitN(directive, ":", 2)

			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				value := strings.TrimSpace(parts[1])

				if key == "filename" {
					hasFilenameDirective = true
					// Save previous file if any
					if currentFile != "" {
						p.virtualFiles[currentFile] = strings.Join(currentContent, "\n")
					}
					// Start new file
					currentFile = value
					currentContent = []string{}
				} else {
					p.compilerOptions[key] = value
				}
			}
			// Skip this line - it's a directive, not actual code
			continue
		}

		// If we're collecting content for a virtual file
		if hasFilenameDirective && currentFile != "" {
			currentContent = append(currentContent, line)
		} else {
			// No @filename directive yet, accumulate cleaned lines
			cleanedLines = append(cleanedLines, line)
		}
	}

	// Save the last file if any
	if currentFile != "" {
		p.virtualFiles[currentFile] = strings.Join(currentContent, "\n")

		// For multi-file tests, parse only the first .d.ts file (declarations)
		// If no .d.ts, parse the first .ts file
		var targetContent string
		foundDts := false

		for filename, content := range p.virtualFiles {
			if strings.HasSuffix(filename, ".d.ts") {
				targetContent = content
				foundDts = true
				break
			}
		}

		if !foundDts {
			for filename, content := range p.virtualFiles {
				if strings.HasSuffix(filename, ".ts") {
					targetContent = content
					break
				}
			}
		}

		if targetContent != "" {
			p.source = targetContent
			p.pos = 0
			p.line = 1
			p.column = 1
		}
	} else if len(cleanedLines) < len(lines) {
		// No @filename directives but had other compiler directives
		// Use the cleaned source without the directives
		p.source = strings.Join(cleanedLines, "\n")
		p.pos = 0
		p.line = 1
		p.column = 1
	}
}
