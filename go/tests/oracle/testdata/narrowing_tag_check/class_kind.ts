// graphql's shape beside a class whose own field is named kind, as the port's Token is (parser.ts's getTokenDesc): a
// narrowing by a literal tag registers no view, so no read of a field named kind is judged by its name, and the
// token's kind is read as the class's own.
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
type List = { readonly kind: 'list'; readonly nodes: readonly number[] };
type Value = Text | List;
interface Field {
    value: Value;
}
const list: List = { kind: 'list', nodes: [1, 2, 3] };
function keep(field: Field): void {
    field.value = field.value;
}
function outline(field: Field): string {
    const parts: string[] = [];
    switch(field.value.kind) {
        case 'text':
            keep(field);
            parts.push(field.value.text);
            break;
        case 'list':
            keep(field);
            parts.push(String(field.value.nodes.length));
            break;
    }
    return parts.join(',');
}
function describe(token: Token): string {
    return token.kind + (token.value !== undefined ? ` "${token.value}"` : '');
}
console.log(outline({ value: list }));
console.log(describe(new Token('Name', 'x')));
