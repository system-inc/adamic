// The same pair read the other way: the arm narrowed to is the readonly one, its array sliced after the call, while
// the other arm declares the same name as a writable array.
type Fixed = { readonly kind: 'fixed'; readonly nodes: readonly number[] };
type Open = { readonly kind: 'open'; nodes: number[] };
type Value = Fixed | Open;
interface Field {
    value: Value;
}
function keep(field: Field): void {
    field.value = field.value;
}
function copy(field: Field): string {
    if(field.value.kind === 'fixed') {
        keep(field);
        return field.value.nodes.slice(0).join(',');
    }
    return 'none';
}
console.log(copy({ value: { kind: 'fixed', nodes: [1, 2] } }));
console.log(copy({ value: { kind: 'open', nodes: [3] } }));
