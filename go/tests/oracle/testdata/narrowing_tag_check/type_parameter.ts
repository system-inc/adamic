// graphql's shape with the arm's array typed by a type parameter: the tag still tells List<T> from Text.
type Text = { readonly kind: 'text'; readonly text: string };
type List<T> = { readonly kind: 'list'; readonly nodes: readonly T[] };
interface Field<T> {
    value: Text | List<T>;
}
function keep<T>(field: Field<T>): void {
    field.value = field.value;
}
function outline<T>(field: Field<T>): string {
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
const list: List<number> = { kind: 'list', nodes: [1, 2, 3] };
console.log(outline<number>({ value: list }));
