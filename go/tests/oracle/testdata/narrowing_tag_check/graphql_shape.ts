// graphql's outline() cut down (stage1/cohere/graphql/main.ts): a field narrowed by its kind across a call that
// may write it again, an arm holding a readonly array no other arm declares, and a local array pushed and sliced.
type Text = { readonly kind: 'text'; readonly text: string };
type List = { readonly kind: 'list'; readonly nodes: readonly number[] };
type Value = Text | List;
interface Field {
    value: Value;
}
const list: List = { kind: 'list', nodes: [1, 2, 3] };
const text: Text = { kind: 'text', text: 'hi' };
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
    return parts.slice(0).join(',');
}
console.log(outline({ value: list }));
console.log(outline({ value: text }));
