package module_graph

import (
	"fmt"
	"strconv"
	"strings"
)

// A goModToken is one token of a go.mod line: its text, unquoted when it was a string, and whether it was one, since a
// quoted ( or => is a path, never the punctuation or the arrow.
type goModToken struct {
	text        string
	quoted      bool
	punctuation bool
}

// is says whether the token is the punctuation mark mark.
func (token goModToken) is(mark string) bool {
	return token.punctuation && token.text == mark
}

// spelled is the token as a directive's line spells it: quoted when it was a string.
func (token goModToken) spelled() string {
	if token.quoted {
		return strconv.Quote(token.text)
	}
	return token.text
}

// goModTokens is one go.mod line's tokens.
func goModTokens(line string) ([]goModToken, error) {
	var found []goModToken
	for index := 0; index < len(line); {
		switch character := line[index]; {
		case character == ' ' || character == '\t' || character == '\r':
			index++
		case strings.HasPrefix(line[index:], "//"):
			return found, nil
		case strings.ContainsRune("()[]{},", rune(character)):
			found = append(found, goModToken{text: string(character), punctuation: true})
			index++
		case character == '"' || character == '`':
			end := index + 1
			for end < len(line) && line[end] != character {
				if character == '"' && line[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(line) {
				return nil, fmt.Errorf("a string that doesn't end on its line")
			}
			unquoted, unquoteError := strconv.Unquote(line[index : end+1])
			if unquoteError != nil {
				return nil, unquoteError
			}
			found = append(found, goModToken{text: unquoted, quoted: true})
			index = end + 1
		default:
			end := index
			for end < len(line) &&
				!strings.ContainsRune(" \t\r()[]{},", rune(line[end])) &&
				!strings.HasPrefix(line[end:], "//") {
				end++
			}
			found = append(found, goModToken{text: line[index:end]})
			index = end
		}
	}
	return found, nil
}
