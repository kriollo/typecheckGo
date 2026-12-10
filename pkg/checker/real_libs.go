package checker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"tstypechecker/pkg/ast"
	"tstypechecker/pkg/symbols"
	"tstypechecker/pkg/types"
)

// real_libs.go loads the standard library declarations shipped by TypeScript.
//
// The older loader in checker_libs.go only scans individual lines and registers
// synthetic any-typed symbols. That is useful as a permissive fallback, but it
// cannot safely read modern lib.*.d.ts files. The loader below deliberately
// scans declarations without trying to type-check the libraries themselves:
// TypeScript's standard libraries contain syntax which this checker does not
// implement yet. We extract real declaration names and member names while
// leaving member types as any; that removes false "cannot find name/property"
// errors without inventing incorrect type relationships.

func libReferencesInSource(source string) []string {
	var references []string
	for _, rawLine := range strings.Split(source, "\n") {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "///") || !strings.Contains(line, "<reference") {
			continue
		}
		if name, ok := quotedAttribute(line, "lib"); ok && name != "" {
			references = append(references, name)
		}
	}
	return references
}

// quotedAttribute reads a simple quoted XML-style attribute. TypeScript's
// /// references are single-line comments, so no full XML parser is needed.
func quotedAttribute(line, attribute string) (string, bool) {
	searchFrom := 0
	for searchFrom < len(line) {
		relative := strings.Index(line[searchFrom:], attribute)
		if relative == -1 {
			return "", false
		}
		start := searchFrom + relative
		end := start + len(attribute)

		// Avoid matching e.g. data-lib= or library=.
		if start > 0 {
			previous := line[start-1]
			if previous != ' ' && previous != '\t' && previous != '\r' && previous != '<' && previous != '/' {
				searchFrom = end
				continue
			}
		}

		i := end
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= len(line) || line[i] != '=' {
			searchFrom = end
			continue
		}
		i++
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= len(line) || (line[i] != '"' && line[i] != '\'') {
			searchFrom = end
			continue
		}

		quote := line[i]
		i++
		valueStart := i
		for i < len(line) && line[i] != quote {
			i++
		}
		if i >= len(line) {
			return "", false
		}
		return line[valueStart:i], true
	}
	return "", false
}

var missingLibWarning sync.Once

// loadRealTypeScriptLibs finds TypeScript's lib directory and loads the
// requested libraries, recursively following /// <reference lib="..." />.
func (tc *TypeChecker) loadRealTypeScriptLibs(libs []string) int {
	rootDir := "."
	if tc.moduleResolver != nil && tc.moduleResolver.GetRootDir() != "" {
		rootDir = tc.moduleResolver.GetRootDir()
	}

	libDir := findRealTypeScriptLibDir(rootDir)
	if libDir == "" {
		// Without lib.*.d.ts, globals like console/Promise/Math are unknown and
		// every file reports TS2304; say why once instead of failing silently.
		missingLibWarning.Do(func() {
			fmt.Fprintf(os.Stderr, "Warning: TypeScript lib directory not found (root: %s). Install 'typescript' in the project or set TYPESCRIPT_LIB_PATH.\n", rootDir)
		})
		return 0
	}

	tc.typescriptLibPath = libDir
	if tc.loadedLibFiles == nil {
		tc.loadedLibFiles = make(map[string]bool)
	}
	if tc.globalEnv == nil {
		tc.globalEnv = &types.GlobalEnvironment{
			Types:   make(map[string]*types.Type),
			Objects: make(map[string]*types.Type),
		}
	}
	if tc.globalEnv.Types == nil {
		tc.globalEnv.Types = make(map[string]*types.Type)
	}
	if tc.globalEnv.Objects == nil {
		tc.globalEnv.Objects = make(map[string]*types.Type)
	}
	if tc.symbolTable == nil {
		return 0
	}
	if tc.symbolTable.Global != nil && tc.symbolTable.Global.Symbols == nil {
		tc.symbolTable.Global.Symbols = make(map[string]*symbols.Symbol)
	}

	if len(libs) == 0 {
		libs = []string{"lib.es5.d.ts", "lib.dom.d.ts"}
	}

	files := make([]string, 0)
	seen := make(map[string]bool)
	for _, lib := range libs {
		if lib == "" {
			continue
		}
		collectRealLibFile(libDir, lib, seen, &files)
	}

	// lib.es5.d.ts contains String, Number, Error, Array, Object, Function and
	// the other intrinsic constructors. TypeScript's aggregate libs reference
	// it, but include it explicitly for small/custom lib configurations too.
	es5Path := filepath.Join(libDir, "lib.es5.d.ts")
	if _, err := os.Stat(es5Path); err == nil {
		collectRealLibFile(libDir, "lib.es5.d.ts", seen, &files)
	}

	loaded := 0
	for _, filePath := range files {
		key := canonicalLibPath(filePath)
		if tc.loadedLibFiles[key] {
			continue
		}

		if err := scanRealLibFile(tc, filePath); err != nil {
			if debugLibLoadingEnabled {
				fmt.Fprintf(os.Stderr, "Could not scan lib file %s: %v\n", filePath, err)
			}
			continue
		}

		tc.loadedLibFiles[key] = true
		// Keep the historical key as well; lazy loading checks both forms in
		// different parts of the checker.
		tc.loadedLibFiles[filePath] = true
		loaded++
		if debugLibLoadingEnabled {
			fmt.Fprintf(os.Stderr, "Loaded real TypeScript lib: %s\n", filePath)
		}
	}

	return loaded
}

func findRealTypeScriptLibDir(rootDir string) string {
	if rootDir == "" {
		rootDir = "."
	}

	for _, envName := range []string{"TYPESCRIPT_LIB_PATH", "TYPESCRIPT_LIB", "TSCHECK_TYPESCRIPT_LIB"} {
		if value := os.Getenv(envName); value != "" {
			if dir := normalizeTypeScriptLibDir(value); dir != "" {
				return dir
			}
		}
	}

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		absRoot = rootDir
	}

	// Direct project installations and pnpm/npm workspaces. Walking ancestors
	// also lets a project use TypeScript installed at a workspace root.
	for dir := absRoot; ; dir = filepath.Dir(dir) {
		candidates := []string{
			filepath.Join(dir, "node_modules", "typescript", "lib"),
			filepath.Join(dir, "node_modules", "@typescript", "native-preview-win32-x64", "lib"),
			filepath.Join(dir, "node_modules", "@typescript", "native-preview-linux-x64", "lib"),
			filepath.Join(dir, "node_modules", "@typescript", "native-preview-darwin-arm64", "lib"),
		}
		for _, candidate := range candidates {
			if isTypeScriptLibDir(candidate) {
				return candidate
			}
		}

		if pnpmDir := filepath.Join(dir, "node_modules", ".pnpm"); pnpmDir != "" {
			if found := findPnpmTypeScriptLibDir(pnpmDir); found != "" {
				return found
			}
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}

	// A small number of system-wide installations.
	for _, candidate := range []string{
		filepath.Join(string(os.PathSeparator), "usr", "local", "lib", "node_modules", "typescript", "lib"),
		filepath.Join(string(os.PathSeparator), "usr", "lib", "node_modules", "typescript", "lib"),
		filepath.Join(string(os.PathSeparator), "opt", "node_modules", "typescript", "lib"),
	} {
		if isTypeScriptLibDir(candidate) {
			return candidate
		}
	}

	return ""
}

func normalizeTypeScriptLibDir(value string) string {
	if value == "" {
		return ""
	}
	if isTypeScriptLibDir(value) {
		return value
	}
	if isTypeScriptLibDir(filepath.Join(value, "lib")) {
		return filepath.Join(value, "lib")
	}
	return ""
}

func findPnpmTypeScriptLibDir(pnpmDir string) string {
	entries, err := os.ReadDir(pnpmDir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "typescript@") {
			continue
		}
		candidate := filepath.Join(pnpmDir, entry.Name(), "node_modules", "typescript", "lib")
		if isTypeScriptLibDir(candidate) {
			return candidate
		}
	}
	return ""
}

func isTypeScriptLibDir(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "lib.es5.d.ts"))
	return err == nil && !info.IsDir()
}

func canonicalLibPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Clean(path)
}

func realLibFileName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}

	// Permit callers to pass an actual file name/path.
	if strings.HasSuffix(strings.ToLower(name), ".d.ts") {
		if strings.ContainsAny(name, `/\\`) {
			return filepath.Clean(name)
		}
		return filepath.Base(name)
	}

	lower := strings.ToLower(name)
	lower = strings.TrimPrefix(lower, "lib.")
	lower = strings.TrimSuffix(lower, ".d.ts")

	switch lower {
	case "es6":
		lower = "es2015"
	case "es2015.core", "es2015.collection":
		// Keep component libraries when explicitly requested.
	case "":
		return ""
	}

	return "lib." + lower + ".d.ts"
}

func collectRealLibFile(libDir, name string, seen map[string]bool, files *[]string) {
	if name == "" {
		return
	}

	var fullPath string
	if strings.HasSuffix(strings.ToLower(name), ".d.ts") && strings.ContainsAny(name, `/\\`) {
		fullPath = name
		if !filepath.IsAbs(fullPath) {
			fullPath = filepath.Join(libDir, fullPath)
		}
	} else {
		fileName := realLibFileName(name)
		if fileName == "" {
			return
		}
		if filepath.IsAbs(fileName) {
			fullPath = fileName
		} else {
			fullPath = filepath.Join(libDir, fileName)
		}
	}

	fullPath = filepath.Clean(fullPath)
	key := canonicalLibPath(fullPath)
	if seen[key] {
		return
	}
	seen[key] = true

	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		return
	}

	content, err := os.ReadFile(fullPath)
	if err == nil {
		for _, referencedLib := range libReferencesInSource(string(content)) {
			collectRealLibFile(libDir, referencedLib, seen, files)
		}
	}

	*files = append(*files, fullPath)
}

func scanRealLibFile(tc *TypeChecker, filePath string) (err error) {
	// Real standard libraries contain syntax outside this checker's grammar.
	// A malformed/unfamiliar declaration must never abort checking user code.
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic while scanning: %v", recovered)
		}
	}()

	content, readErr := os.ReadFile(filePath)
	if readErr != nil {
		return readErr
	}

	tokens := tokenizeLibDTS(string(content))
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]

		if tok == "declare" {
			continue
		}

		if tok == "export" {
			// Strip leading export/declare modifiers and let the normal
			// declaration cases below process the declaration itself.
			next := i + 1
			if next < len(tokens) && tokens[next] == "declare" {
				next++
			}
			if next < len(tokens) && tokens[next] == "abstract" {
				next++
			}
			if next < len(tokens) && tokens[next] == "default" {
				next++
			}
			if next < len(tokens) {
				switch tokens[next] {
				case "interface", "type", "var", "let", "const", "function", "class", "namespace", "module":
					i = next - 1
				}
			}
			continue
		}

		if tok == "abstract" {
			continue
		}

		if tok == "interface" {
			if i+1 >= len(tokens) || !isLibIdentifier(tokens[i+1]) {
				continue
			}
			name := tokens[i+1]
			open := findLibToken(tokens, i+2, "{", "{", "}", true)
			if open == -1 {
				continue
			}
			close := findMatchingLibBrace(tokens, open)
			if close == -1 {
				close = len(tokens) - 1
			}
			end := close
			extendsNames := extractLibInterfaceExtends(tokens[i+2 : open])
			if end > open {
				members := extractLibInterfaceMemberNames(tokens[open+1 : end])
				registerRealLibInterface(tc, name, members, extendsNames)
			} else {
				registerRealLibInterface(tc, name, nil, extendsNames)
			}
			i = close
			continue
		}

		if tok == "type" {
			if i+1 < len(tokens) && isLibIdentifier(tokens[i+1]) {
				registerRealLibTypeAlias(tc, tokens[i+1])
			}
			continue
		}

		if tok == "var" || tok == "let" || tok == "const" {
			if i+1 < len(tokens) && isLibIdentifier(tokens[i+1]) {
				valueType := extractLibVariableTypeTokens(tokens, i+2)
				registerRealLibValue(tc, tokens[i+1], symbols.VariableSymbol, libValueTypeIsConstructor(valueType))
			}
			continue
		}

		if tok == "function" {
			if i+1 < len(tokens) && isLibIdentifier(tokens[i+1]) {
				registerRealLibValue(tc, tokens[i+1], symbols.FunctionSymbol)
			}
			continue
		}

		if tok == "class" {
			if i+1 < len(tokens) && isLibIdentifier(tokens[i+1]) {
				name := tokens[i+1]
				registerRealLibClassOrNamespace(tc, name, symbols.ClassSymbol, true)
				// Let scanning continue into class bodies only when simple;
				// nested type declarations are not global in TypeScript anyway.
				if open := findLibToken(tokens, i+2, "{", "{", "}", true); open != -1 {
					if close := findMatchingLibBrace(tokens, open); close != -1 {
						i = close
					}
				}
			}
			continue
		}

		if tok == "namespace" || tok == "module" {
			if i+1 < len(tokens) && isLibIdentifier(tokens[i+1]) {
				registerRealLibClassOrNamespace(tc, tokens[i+1], symbols.ModuleSymbol, false)
			}
			// Skip a namespace body. Members are namespaced in TypeScript and
			// registering them globally would create false information.
			if open := findLibToken(tokens, i+2, "{", "{", "}", true); open != -1 {
				if close := findMatchingLibBrace(tokens, open); close != -1 {
					i = close
				}
			}
			continue
		}
	}

	return nil
}

func registerRealLibInterface(tc *TypeChecker, name string, memberNames []string, extendsNames []string) {
	if name == "" {
		return
	}

	global := tc.symbolTable.Global
	if global == nil {
		return
	}
	if global.Symbols == nil {
		global.Symbols = make(map[string]*symbols.Symbol)
	}

	sym, exists := global.Symbols[name]
	if exists && sym.Type != symbols.InterfaceSymbol {
		// Do not overwrite an existing class/alias/node_modules declaration.
		return
	}
	if !exists {
		sym = &symbols.Symbol{
			Name:    name,
			Type:    symbols.InterfaceSymbol,
			Mutable: false,
			Scope:   global,
		}
		global.Symbols[name] = sym
	}
	sym.FromDTS = true

	var decl *ast.InterfaceDeclaration
	if sym.Node == nil {
		decl = &ast.InterfaceDeclaration{
			ID:      &ast.Identifier{Name: name},
			Members: []ast.TypeMember{},
		}
		sym.Node = decl
	} else if existingDecl, ok := sym.Node.(*ast.InterfaceDeclaration); ok {
		decl = existingDecl
	} else {
		return
	}
	if decl.ID == nil {
		decl.ID = &ast.Identifier{Name: name}
	}

	if len(extendsNames) > 0 {
		alreadyExtended := make(map[string]bool)
		for _, extendType := range decl.Extends {
			if typeRef, ok := extendType.(*ast.TypeReference); ok {
				alreadyExtended[typeRef.Name] = true
			}
		}
		for _, extendName := range extendsNames {
			if extendName == "" || extendName == name || alreadyExtended[extendName] {
				continue
			}
			decl.Extends = append(decl.Extends, &ast.TypeReference{Name: extendName})
			alreadyExtended[extendName] = true
		}
	}

	present := make(map[string]bool)
	for _, member := range decl.Members {
		if prop, ok := member.(ast.InterfaceProperty); ok && prop.Key != nil {
			present[prop.Key.Name] = true
		} else if prop, ok := member.(*ast.InterfaceProperty); ok && prop.Key != nil {
			present[prop.Key.Name] = true
		}
	}

	anyType := &ast.TypeReference{Name: "any"}
	for _, memberName := range memberNames {
		if memberName == "" || present[memberName] {
			continue
		}
		decl.Members = append(decl.Members, ast.InterfaceProperty{
			Key:   &ast.Identifier{Name: memberName},
			Value: anyType,
		})
		present[memberName] = true
	}

	if sym.ResolvedType == nil {
		sym.ResolvedType = types.NewObjectType(name, make(map[string]*types.Type))
	}
	if sym.ResolvedType.Kind == types.ObjectType {
		if sym.ResolvedType.Properties == nil {
			sym.ResolvedType.Properties = make(map[string]*types.Type)
		}
		for _, memberName := range memberNames {
			if memberName != "" && sym.ResolvedType.Properties[memberName] == nil {
				sym.ResolvedType.Properties[memberName] = types.Any
			}
		}
	}

	if _, typeExists := tc.globalEnv.Types[name]; !typeExists {
		tc.globalEnv.Types[name] = sym.ResolvedType
	} else if current := tc.globalEnv.Types[name]; current != nil && current.Kind == types.ObjectType {
		if current.Properties == nil {
			current.Properties = make(map[string]*types.Type)
		}
		for _, memberName := range memberNames {
			if memberName != "" && current.Properties[memberName] == nil {
				current.Properties[memberName] = types.Any
			}
		}
	}
}

func extractLibVariableTypeTokens(tokens []string, start int) []string {
	i := start
	for i < len(tokens) && tokens[i] != ":" {
		if tokens[i] == ";" || tokens[i] == "=" || tokens[i] == "}" {
			return nil
		}
		i++
	}
	if i >= len(tokens) {
		return nil
	}
	i++

	var typeTokens []string
	curlyDepth := 0
	parenDepth := 0
	bracketDepth := 0
	angleDepth := 0
	for ; i < len(tokens); i++ {
		tok := tokens[i]
		if curlyDepth == 0 && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 {
			if tok == ";" || tok == "=" {
				break
			}
		}

		typeTokens = append(typeTokens, tok)
		switch tok {
		case "{":
			curlyDepth++
		case "}":
			if curlyDepth > 0 {
				curlyDepth--
			}
		case "(":
			parenDepth++
		case ")":
			if parenDepth > 0 {
				parenDepth--
			}
		case "[":
			bracketDepth++
		case "]":
			if bracketDepth > 0 {
				bracketDepth--
			}
		case "<":
			angleDepth++
		case ">":
			isArrow := i > start && tokens[i-1] == "="
			if !isArrow && angleDepth > 0 {
				angleDepth--
			}
		}
	}
	return typeTokens
}

func libValueTypeIsConstructor(typeTokens []string) bool {
	if len(typeTokens) == 1 && strings.HasSuffix(typeTokens[0], "Constructor") {
		return true
	}

	curlyDepth := 0
	for _, tok := range typeTokens {
		switch tok {
		case "{":
			curlyDepth++
		case "}":
			if curlyDepth > 0 {
				curlyDepth--
			}
		case "new":
			if curlyDepth == 1 {
				return true
			}
		}
	}
	return false
}

func registerRealLibValue(tc *TypeChecker, name string, kind symbols.SymbolType, constructor ...bool) {
	if name == "" || tc.symbolTable.Global == nil {
		return
	}
	global := tc.symbolTable.Global
	if global.Symbols == nil {
		global.Symbols = make(map[string]*symbols.Symbol)
	}

	sym, exists := global.Symbols[name]
	if !exists {
		sym = &symbols.Symbol{Name: name, Type: kind, Scope: global}
		global.Symbols[name] = sym
	}
	sym.FromDTS = true
	if kind == symbols.FunctionSymbol {
		sym.IsFunction = true
		if sym.Type == symbols.VariableSymbol {
			sym.Type = symbols.FunctionSymbol
		}
	}
	if len(constructor) > 0 && constructor[0] {
		sym.IsConstructor = true
		sym.IsFunction = true
	}

	if _, ok := tc.globalEnv.Objects[name]; !ok {
		tc.globalEnv.Objects[name] = types.Any
	}
}

func registerRealLibTypeAlias(tc *TypeChecker, name string) {
	if name == "" || tc.symbolTable.Global == nil {
		return
	}
	global := tc.symbolTable.Global
	if global.Symbols == nil {
		global.Symbols = make(map[string]*symbols.Symbol)
	}
	if _, exists := global.Symbols[name]; exists {
		global.Symbols[name].FromDTS = true
		return
	}
	global.Symbols[name] = &symbols.Symbol{
		Name:    name,
		Type:    symbols.TypeAliasSymbol,
		Scope:   global,
		FromDTS: true,
		Mutable: false,
	}
}

func registerRealLibClassOrNamespace(tc *TypeChecker, name string, kind symbols.SymbolType, typeAndValue bool) {
	if name == "" || tc.symbolTable.Global == nil {
		return
	}
	global := tc.symbolTable.Global
	if global.Symbols == nil {
		global.Symbols = make(map[string]*symbols.Symbol)
	}

	sym, exists := global.Symbols[name]
	if !exists {
		sym = &symbols.Symbol{Name: name, Type: kind, Scope: global}
		global.Symbols[name] = sym
	}
	sym.FromDTS = true

	if _, ok := tc.globalEnv.Objects[name]; !ok {
		tc.globalEnv.Objects[name] = types.Any
	}
	if typeAndValue {
		// Preserve an already registered interface/class type; otherwise expose
		// the class name for type references and instance checking.
		if _, ok := tc.globalEnv.Types[name]; !ok {
			tc.globalEnv.Types[name] = types.Any
		}
	}
}

// tokenizeLibDTS produces a small, permissive token stream. It intentionally
// does not reject unknown type syntax; it only finds declaration boundaries.
func tokenizeLibDTS(source string) []string {
	var tokens []string
	for i := 0; i < len(source); {
		c := source[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v' {
			i++
			continue
		}

		if c == '/' && i+1 < len(source) && source[i+1] == '/' {
			i += 2
			for i < len(source) && source[i] != '\n' && source[i] != '\r' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(source) && source[i+1] == '*' {
			i += 2
			for i+1 < len(source) && !(source[i] == '*' && source[i+1] == '/') {
				i++
			}
			if i+1 < len(source) {
				i += 2
			} else {
				i = len(source)
			}
			continue
		}

		if c == '\'' || c == '"' || c == '`' {
			quote := c
			start := i
			i++
			for i < len(source) {
				if source[i] == '\\' && i+1 < len(source) {
					i += 2
					continue
				}
				if source[i] == quote {
					i++
					break
				}
				i++
			}
			tokens = append(tokens, source[start:min(i, len(source))])
			continue
		}

		if isLibIdentStart(c) {
			start := i
			i++
			for i < len(source) && isLibIdentPart(source[i]) {
				i++
			}
			tokens = append(tokens, source[start:i])
			continue
		}

		if c >= '0' && c <= '9' {
			start := i
			i++
			for i < len(source) && (isLibIdentPart(source[i]) || source[i] == '.') {
				i++
			}
			tokens = append(tokens, source[start:i])
			continue
		}

		// Multi-character operators are irrelevant to declaration scanning,
		// but keeping `...` together avoids accidental member extraction.
		if c == '.' && i+2 < len(source) && source[i+1] == '.' && source[i+2] == '.' {
			tokens = append(tokens, "...")
			i += 3
			continue
		}

		tokens = append(tokens, string(c))
		i++
	}
	return tokens
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func isLibIdentStart(c byte) bool {
	return c == '_' || c == '$' || c == '#' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isLibIdentPart(c byte) bool {
	return isLibIdentStart(c) || (c >= '0' && c <= '9')
}

func isLibIdentifier(token string) bool {
	if token == "" || strings.HasPrefix(token, "\"") || strings.HasPrefix(token, "'") || strings.HasPrefix(token, "`") {
		return false
	}
	if token[0] >= '0' && token[0] <= '9' {
		return false
	}
	return isLibIdentStart(token[0])
}

func findLibToken(tokens []string, start int, wanted, open, close string, trackAngles bool) int {
	angleDepth := 0
	parenDepth := 0
	bracketDepth := 0
	curlyDepth := 0
	for i := start; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == wanted && angleDepth == 0 && parenDepth == 0 && bracketDepth == 0 && curlyDepth == 0 {
			return i
		}
		switch tok {
		case open:
			if wanted == open {
				// The caller checks the wanted token above. Keep nested
				// tracking separate for object types in extends clauses.
			}
			curlyDepth++
		case close:
			if curlyDepth > 0 {
				curlyDepth--
			}
		case "(":
			parenDepth++
		case ")":
			if parenDepth > 0 {
				parenDepth--
			}
		case "[":
			bracketDepth++
		case "]":
			if bracketDepth > 0 {
				bracketDepth--
			}
		case "<":
			if trackAngles {
				angleDepth++
			}
		case ">":
			if trackAngles && angleDepth > 0 {
				angleDepth--
			}
		case ";":
			if curlyDepth == 0 && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 {
				return -1
			}
		}
	}
	return -1
}

func findMatchingLibBrace(tokens []string, open int) int {
	if open < 0 || open >= len(tokens) || tokens[open] != "{" {
		return -1
	}
	depth := 0
	for i := open; i < len(tokens); i++ {
		switch tokens[i] {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func extractLibInterfaceExtends(tokens []string) []string {
	var names []string
	i := 0
	angleDepth := 0

	// Interface type parameters can themselves contain `extends`. Find only
	// the `extends` clause after `<T...>`, not a constraint on T.
	for ; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok {
		case "<":
			angleDepth++
		case ">":
			isArrow := i > 0 && tokens[i-1] == "="
			if !isArrow && angleDepth > 0 {
				angleDepth--
			}
		case "{":
			if angleDepth == 0 {
				return nil
			}
		case "extends":
			if angleDepth == 0 {
				i++
				goto collectExtends
			}
		}
	}

collectExtends:
	if i >= len(tokens) {
		return nil
	}

	angleDepth = 0
	wantName := true
	for ; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "{" && angleDepth == 0 {
			break
		}

		if wantName && isLibIdentifier(tok) {
			names = append(names, tok)
			wantName = false
			continue
		}

		switch tok {
		case "<":
			angleDepth++
		case ">":
			isArrow := i > 0 && tokens[i-1] == "="
			if !isArrow && angleDepth > 0 {
				angleDepth--
			}
		case ",":
			if angleDepth == 0 {
				wantName = true
			}
		}
	}

	return names
}

func extractLibInterfaceMemberNames(tokens []string) []string {
	var names []string
	seen := make(map[string]bool)
	members := splitLibInterfaceMembers(tokens)
	for _, member := range members {
		name := libMemberName(member)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

func splitLibInterfaceMembers(tokens []string) [][]string {
	var result [][]string
	start := 0
	curlyDepth := 0
	parenDepth := 0
	bracketDepth := 0
	angleDepth := 0

	for i, tok := range tokens {
		switch tok {
		case "{":
			curlyDepth++
		case "}":
			if curlyDepth > 0 {
				curlyDepth--
			}
		case "(":
			parenDepth++
		case ")":
			if parenDepth > 0 {
				parenDepth--
			}
		case "[":
			bracketDepth++
		case "]":
			if bracketDepth > 0 {
				bracketDepth--
			}
		case "<":
			angleDepth++
		case ">":
			if angleDepth > 0 {
				angleDepth--
			}
		case ";":
			if curlyDepth == 0 && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 {
				if i > start {
					result = append(result, tokens[start:i])
				}
				start = i + 1
			}
		case ",":
			if curlyDepth == 0 && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 {
				if i > start {
					result = append(result, tokens[start:i])
				}
				start = i + 1
			}
		}
	}
	if start < len(tokens) {
		if remaining := tokens[start:]; len(remaining) > 0 {
			result = append(result, remaining)
		}
	}
	return result
}

func libMemberName(member []string) string {
	if len(member) == 0 {
		return ""
	}

	i := 0
	if member[i] == "readonly" && i+1 < len(member) {
		next := member[i+1]
		if next != ":" && next != "?" && next != "(" && next != "<" && next != ";" && next != "," {
			i++
		}
	}
	if i < len(member) && (member[i] == "get" || member[i] == "set") && i+2 < len(member) {
		if isLibIdentifier(member[i+1]) && (member[i+2] == "(" || member[i+2] == "<") {
			i++
		}
	}
	if i >= len(member) {
		return ""
	}

	// Constructor/call/index signatures have no named property.
	if member[i] == "(" || member[i] == "[" || member[i] == "<" || member[i] == "new" {
		return ""
	}

	candidate := member[i]
	if !isLibIdentifier(candidate) && !isQuotedLibProperty(candidate) && !isNumericLibProperty(candidate) {
		return ""
	}
	if isQuotedLibProperty(candidate) {
		candidate = strings.Trim(candidate[1:len(candidate)-1], " ")
		if len(candidate) >= 2 {
			// Unescape the common quoted property escape. Exotic escapes are
			// harmless: we only need the property name for permissive checks.
			candidate = strings.ReplaceAll(candidate, `\"`, `"`)
			candidate = strings.ReplaceAll(candidate, `\'`, `'`)
		}
	}

	next := i + 1
	if next < len(member) && member[next] == "?" {
		next++
	}
	if next >= len(member) {
		// A trailing member name without a type/method marker. TypeScript
		// permits implicit-any properties in some declaration contexts.
		return candidate
	}
	switch member[next] {
	case ":", "(", "<", ",", ";":
		return candidate
	}
	// Some TypeScript libraries separate pieces with whitespace but no
	// semicolon. Accept a name followed by a type colon after modifiers.
	if len(member) > next && member[next] == "=" {
		return candidate
	}
	return ""
}

func isQuotedLibProperty(token string) bool {
	if len(token) < 2 {
		return false
	}
	return (token[0] == '"' && token[len(token)-1] == '"') || (token[0] == '\'' && token[len(token)-1] == '\'')
}

func isNumericLibProperty(token string) bool {
	if token == "" {
		return false
	}
	for i := 0; i < len(token); i++ {
		if token[i] < '0' || token[i] > '9' {
			return false
		}
	}
	return true
}
