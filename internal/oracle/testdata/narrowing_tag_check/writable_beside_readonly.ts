// A readonly array beside a writable one under the same name (Adamic's row on #ga8cxre): the arm narrowed to is the
// writable one, and the stale value really holds the readonly array, pushed through the writable arm.
type Fixed = { readonly kind: 'fixed'; readonly nodes: readonly number[] };
type Open = { readonly kind: 'open'; nodes: number[] };
type Value = Fixed | Open;
interface Field {
    value: Value;
}
const fixed: Fixed = { kind: 'fixed', nodes: [1, 2] };
function reset(field: Field): void {
    field.value = fixed;
}
function grow(field: Field): string {
    if(field.value.kind === 'open') {
        reset(field);
        field.value.nodes.push(3);
        return String(field.value.nodes.length);
    }
    return 'none';
}
console.log(grow({ value: { kind: 'open', nodes: [1] } }));
console.log(String(fixed.nodes.length));
