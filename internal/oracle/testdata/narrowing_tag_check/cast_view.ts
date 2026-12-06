// graphql's shape beside a cast to the same arm: the cast's view shares the arm's contracts, and its array is
// sliced.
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
function asList(value: Value): List {
    return value as List;
}
function outline(field: Field): string {
    const parts: string[] = [];
    if(field.value.kind === 'list') {
        keep(field);
        parts.push(String(field.value.nodes.length));
    }
    return parts.join(',');
}
console.log(outline({ value: list }));
console.log(asList(list).nodes.slice(1).join(','));
