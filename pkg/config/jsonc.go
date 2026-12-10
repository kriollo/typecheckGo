package config

// stripJSONC removes JSONC comments and trailing commas while preserving
// string contents. TypeScript configuration files are JSON with comments,
// rather than a relaxed syntax for unquoted keys or single-quoted strings.
func stripJSONC(input []byte) []byte {
	withoutComments := make([]byte, 0, len(input))
	inString := false
	escaped := false

	for i := 0; i < len(input); i++ {
		c := input[i]

		if inString {
			withoutComments = append(withoutComments, c)
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}

		if c == '"' {
			inString = true
			withoutComments = append(withoutComments, c)
			continue
		}

		if c == '/' && i+1 < len(input) && input[i+1] == '/' {
			i += 2
			for i < len(input) && input[i] != '\n' && input[i] != '\r' {
				i++
			}
			if i < len(input) {
				withoutComments = append(withoutComments, input[i])
				if input[i] == '\r' && i+1 < len(input) && input[i+1] == '\n' {
					i++
					withoutComments = append(withoutComments, input[i])
				}
			}
			continue
		}

		if c == '/' && i+1 < len(input) && input[i+1] == '*' {
			i += 2
			for i+1 < len(input) && !(input[i] == '*' && input[i+1] == '/') {
				// Preserve line structure for useful JSON error positions.
				if input[i] == '\n' || input[i] == '\r' {
					withoutComments = append(withoutComments, input[i])
					if input[i] == '\r' && i+1 < len(input) && input[i+1] == '\n' {
						i++
						withoutComments = append(withoutComments, input[i])
					}
				}
				i++
			}
			if i+1 < len(input) {
				i++ // consume '*'; loop consumes '/'
			}
			continue
		}

		withoutComments = append(withoutComments, c)
	}

	result := make([]byte, 0, len(withoutComments))
	inString = false
	escaped = false
	for i := 0; i < len(withoutComments); i++ {
		c := withoutComments[i]

		if inString {
			result = append(result, c)
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}

		if c == '"' {
			inString = true
			result = append(result, c)
			continue
		}

		if c == ',' {
			j := i + 1
			for j < len(withoutComments) {
				switch withoutComments[j] {
				case ' ', '\t', '\r', '\n':
					j++
					continue
				}
				break
			}
			if j < len(withoutComments) && (withoutComments[j] == '}' || withoutComments[j] == ']') {
				continue
			}
		}

		result = append(result, c)
	}

	return result
}
