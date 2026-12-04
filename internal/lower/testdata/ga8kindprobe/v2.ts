type TokenKind = 'Name' | 'Brace';
class Token {
  readonly kind: TokenKind;
  readonly value: string | undefined;
  constructor(kind: TokenKind, value: string | undefined) {
    this.kind = kind;
    this.value = value;
  }
}
type Text = { readonly kind: 'text'; readonly text: string };
type Flag = { readonly kind: 'flag'; readonly flag: boolean };
type Value = Text | Flag;
interface Field { value: Value }
function keep(field: Field): void { field.value = field.value; }
function outline(field: Field): string {
  switch (field.value.kind) {
    case 'text':
      keep(field);
      return field.value.text;
    case 'flag':
      keep(field);
      return String(field.value.flag);
  }
}
function describe(tokens: readonly Token[]): string {
  const token = tokens[0];
  return token === undefined ? 'none' : token.kind;
}
console.log(outline({ value: { kind: 'text', text: 'hi' } }));
console.log(describe([new Token('Name', 'x')]));
