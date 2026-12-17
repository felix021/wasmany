package harmony

import (
	"encoding/json"
	"strconv"
	"strings"
)

// NormalizeJSON5 converts HarmonyOS JSON5 files (module.json5, build-profile.json5, oh-package.json5)
// into strict RFC 8259 JSON so Go's stdlib encoding/json can unmarshal them without external dependencies.
func NormalizeJSON5(src []byte) []byte {
	s := string(src)
	var out strings.Builder
	out.Grow(len(s) + 32)

	n := len(s)
	i := 0
	for i < n {
		c := s[i]
		// Line comment //
		if c == '/' && i+1 < n && s[i+1] == '/' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment /* ... */
		if c == '/' && i+1 < n && s[i+1] == '*' {
			i += 2
			for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i += 2
			continue
		}
		// Double-quoted or single-quoted string
		if c == '"' || c == '\'' {
			quote := c
			out.WriteByte('"')
			i++
			for i < n && s[i] != quote {
				if s[i] == '\\' && i+1 < n {
					esc := s[i+1]
					if esc == '\'' {
						out.WriteByte('\'')
					} else if esc == '\n' {
						// multiline continuation
					} else if esc == '\r' {
						if i+2 < n && s[i+2] == '\n' {
							i++
						}
					} else {
						out.WriteByte('\\')
						out.WriteByte(esc)
					}
					i += 2
					continue
				}
				if s[i] == '"' {
					out.WriteString(`\"`)
				} else if s[i] == '\n' {
					out.WriteString(`\n`)
				} else if s[i] == '\r' {
					// skip
				} else {
					out.WriteByte(s[i])
				}
				i++
			}
			if i < n && s[i] == quote {
				i++
			}
			out.WriteByte('"')
			continue
		}
		// Hex literal 0x...
		if c == '0' && i+2 < n && (s[i+1] == 'x' || s[i+1] == 'X') {
			j := i + 2
			for j < n && ((s[j] >= '0' && s[j] <= '9') || (s[j] >= 'a' && s[j] <= 'f') || (s[j] >= 'A' && s[j] <= 'F')) {
				j++
			}
			if v, err := strconv.ParseUint(s[i+2:j], 16, 64); err == nil {
				out.WriteString(strconv.FormatUint(v, 10))
				i = j
				continue
			}
		}
		// Identifier (either true/false/null or unquoted JSON5 object key!)
		if isIdentStart(c) {
			j := i + 1
			for j < n && isIdentPart(s[j]) {
				j++
			}
			word := s[i:j]
			// Peek ahead skipping whitespace/comments for ':'
			k := skipWSAndComments(s, j)
			if k < n && s[k] == ':' {
				out.WriteByte('"')
				out.WriteString(word)
				out.WriteByte('"')
			} else {
				out.WriteString(word)
			}
			i = j
			continue
		}
		// Trailing comma before } or ]
		if c == ',' {
			k := skipWSAndComments(s, i+1)
			if k < n && (s[k] == '}' || s[k] == ']') {
				i++
				continue
			}
		}
		out.WriteByte(c)
		i++
	}
	return []byte(out.String())
}

func UnmarshalJSON5(data []byte, v any) error {
	return json.Unmarshal(NormalizeJSON5(data), v)
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func skipWSAndComments(s string, i int) int {
	n := len(s)
	for i < n {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		if c == '/' && i+1 < n && s[i+1] == '/' {
			i += 2
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && s[i+1] == '*' {
			i += 2
			for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i += 2
			continue
		}
		break
	}
	return i
}
