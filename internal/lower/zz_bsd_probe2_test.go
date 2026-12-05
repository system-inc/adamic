package lower

import (
	"strings"
	"testing"
)

// A probe, never for main (#bsd0fhv): held-Token shapes with no array anywhere, so a nominal-class judgment of
// token.kind by its field name is the only stop the narrowing views can bring.
func TestZZBsdProbe2(t *testing.T) {
	const head = `type TokenKind = 'Name' | 'Brace';
class Token {
  readonly kind: TokenKind;
  readonly value: string | undefined;
  constructor(kind: TokenKind, value: string | undefined) { this.kind = kind; this.value = value; }
}
type Text = { readonly kind: 'text'; readonly text: string };
type List = { readonly kind: 'list'; readonly size: number };
type Value = Text | List;
interface Field { value: Value }
function keep(field: Field): void { field.value = field.value; }
function outline(field: Field): string {
  let out = '';
  switch (field.value.kind) {
    case 'text':
      keep(field);
      out = out + field.value.text;
      break;
    case 'list':
      keep(field);
      out = out + String(field.value.size);
      break;
  }
  return out;
}
function describe(token: Token): string {
  return token.kind + (token.value !== undefined ? ' "' + token.value + '"' : '');
}
`
	const lexerField = `class Lexer {
  token: Token = new Token('Brace', undefined);
  advance(name: string): Token { this.token = new Token('Name', name); return this.token; }
}
`
	const lexerOpaque = `class Lexer {
  token: Token = new Token('Brace', undefined);
}
function setToken(lexer: Lexer, token: Token): void { lexer.token = token; }
`
	const tail = "console.log(outline({ value: { kind: 'list', size: 3 } }));\n"
	for _, row := range []struct{ name, source string }{
		{"G a field holding the token, read after advance", head + lexerField + `const lexer = new Lexer();
lexer.advance('x');
console.log(describe(lexer.token));
` + tail},
		{"H the token stored through an opaque receiver", head + lexerOpaque + `const lexer = new Lexer();
setToken(lexer, new Token('Name', 'x'));
console.log(describe(lexer.token));
` + tail},
		{"I a parser holding the lexer, read through two properties", head + lexerField + `class Parser { readonly lexer: Lexer = new Lexer(); }
const parser = new Parser();
parser.lexer.advance('x');
console.log(describe(parser.lexer.token));
` + tail},
		{"J the token read inside a method, through this", head + lexerOpaque + `class Parser {
  readonly lexer: Lexer = new Lexer();
  desc(): string { return describe(this.lexer.token); }
}
const parser = new Parser();
setToken(parser.lexer, new Token('Name', 'x'));
console.log(parser.desc());
` + tail},
		{"K the kind read directly, not in describe", head + lexerOpaque + `const lexer = new Lexer();
setToken(lexer, new Token('Name', 'x'));
const held = lexer.token;
console.log(held.kind);
` + tail},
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
