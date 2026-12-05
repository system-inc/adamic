package lower

import (
	"os"
	"strings"
	"testing"
)

// A probe, never for main: which shape of a Token held in a lexer's array reaches its kind read with an Unknown
// receiver, as graphql's port's getTokenDesc did, so the view-registered mutant's red row can be chosen by measurement.
func TestZZClassKindHeldProbe(t *testing.T) {
	data, err := os.ReadFile("../oracle/testdata/narrowing_tag_check/class_kind.ts")
	if err != nil {
		t.Fatal(err)
	}
	base := string(data)
	cut := strings.Index(base, "function describe(")
	if cut < 0 {
		t.Fatal("no describe in class_kind.ts")
	}
	prefix := base[:cut] + "function describe(token: Token): string {\n  return token.kind + (token.value !== undefined ? ` \"${token.value}\"` : '');\n}\n"
	outlineCall := "console.log(outline({ value: list }));\n"
	// The port's shape: a lexer holding every token in an array and the current one in a property set from it, a
	// parser holding the lexer, and the description read through parser.lexer.token.
	portLexer := `class Lexer {
  readonly tokens: Token[] = [];
  token: Token;
  index = 0;
  constructor(names: readonly string[]) {
    const start = new Token('Brace', undefined);
    this.token = start;
    this.tokens.push(start);
    for (const name of names) {
      this.tokens.push(new Token('Name', name));
    }
  }
  advance(): Token {
    this.index = this.index + 1;
    const next = this.tokens[this.index];
    if (next !== undefined) {
      this.token = next;
    }
    return this.token;
  }
}
`
	portParser := `class Parser {
  readonly lexer: Lexer;
  constructor(names: readonly string[]) { this.lexer = new Lexer(names); }
  expect(): string {
    this.lexer.advance();
    return describe(this.lexer.token);
  }
}
`
	indexLexer := `class Lexer {
  readonly tokens: Token[] = [];
  constructor(names: readonly string[]) {
    for (const name of names) {
      this.tokens.push(new Token('Name', name));
    }
  }
}
`
	currentLexer := `class Lexer {
  readonly tokens: Token[] = [];
  index = 0;
  constructor(names: readonly string[]) {
    this.tokens.push(new Token('Brace', undefined));
    for (const name of names) {
      this.tokens.push(new Token('Name', name));
    }
  }
  current(): Token {
    const token = this.tokens[this.index];
    if (token === undefined) {
      throw new Error('no token');
    }
    return token;
  }
}
`
	tokenOnlyPrefix := `type TokenKind = 'Name' | 'Brace';
class Token {
  readonly kind: TokenKind;
  readonly value: string | undefined;
  constructor(kind: TokenKind, value: string | undefined) {
    this.kind = kind;
    this.value = value;
  }
}
type Text = { readonly kind: 'text'; readonly text: string };
type List = { readonly kind: 'list'; readonly nodes: readonly number[] };
type Value = Text | List;
interface Field { value: Value }
function keep(field: Field): void { field.value = field.value; }
function first(field: Field): number {
  if (field.value.kind === 'list') {
    keep(field);
    return field.value.nodes.length;
  }
  return 0;
}
function describe(token: Token): string {
  return token.kind + (token.value !== undefined ? ' "' + token.value + '"' : '');
}
console.log(String(first({ value: { kind: 'list', nodes: [1] } })));
`
	for _, row := range []struct{ name, source string }{
		{"A port: parser.lexer.token set from tokens[index]", prefix + portLexer + portParser + outlineCall + "console.log(new Parser(['x']).expect());\n"},
		{"B tokens[0] read by index", prefix + indexLexer + outlineCall + "const lexer = new Lexer(['x']);\nconst held = lexer.tokens[0];\nif (held !== undefined) {\n  console.log(describe(held));\n}\n"},
		{"C current() over tokens[index]", prefix + currentLexer + outlineCall + "const lexer = new Lexer(['x']);\nlexer.index = 1;\nconsole.log(describe(lexer.current()));\n"},
		{"D lexer.token property after advance, no parser", prefix + portLexer + outlineCall + "const lexer = new Lexer(['x']);\nlexer.advance();\nconsole.log(describe(lexer.token));\n"},
		{"E port lexer beside an if narrowing, no array in the narrowing", tokenOnlyPrefix + portLexer + portParser + "console.log(new Parser(['x']).expect());\n"},
		{"F port lexer, outline without join", strings.Replace(prefix, "  return parts.join(',');\n", "  return String(parts.length);\n", 1) + portLexer + portParser + outlineCall + "console.log(new Parser(['x']).expect());\n"},
	} {
		_, err := lowerSourceAs(t, row.source, ".ts")
		answer := "LOWERS"
		if err != nil {
			answer = err.Error()
			if i := strings.Index(answer, "main.ts:"); i >= 0 {
				answer = answer[i:]
			}
		}
		t.Logf("ROW %s: %s", row.name, answer)
	}
}
