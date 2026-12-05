package lower

import (
	"os"
	"strings"
	"testing"
)

// A probe, never for main: what class_kind.ts and its variants answer, so the tag mutant's red row can be chosen by
// measurement after head 2 (confined arrays) landed beneath the tag check.
func TestZZClassKindProbe(t *testing.T) {
	data, err := os.ReadFile("../oracle/testdata/narrowing_tag_check/class_kind.ts")
	if err != nil {
		t.Fatal(err)
	}
	base := string(data)
	escaped := strings.Replace(base, "  return parts.join(',');\n", "  sink(parts);\n  return parts.join(',');\n", 1) + "function sink(xs: string[]): void { console.log(String(xs.length)); }\n"
	noOutline := strings.Replace(base, "console.log(outline({ value: list }));\n", "", 1)
	tokenOnly := `type TokenKind = 'Name' | 'Brace';
class Token {
  readonly kind: TokenKind;
  constructor(kind: TokenKind) { this.kind = kind; }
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
function describe(token: Token): string { return token.kind; }
console.log(String(first({ value: { kind: 'list', nodes: [1] } })));
console.log(describe(new Token('Name')));
`
	for _, row := range []struct{ name, source string }{
		{"class_kind", base},
		{"class_kind with parts handed to a call", escaped},
		{"class_kind without the outline call", noOutline},
		{"token beside an if narrowing, no local array", tokenOnly},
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
