// Two arms declare nodes with different elements, and the arm narrowed to is stale after the call: its element is
// read as a number where the field holds strings.
type Numbers = { readonly kind: 'numbers'; readonly nodes: readonly number[] };
type Words = { readonly kind: 'words'; readonly nodes: readonly string[] };
type Value = Numbers | Words;
interface Field {
    value: Value;
}
const words: Words = { kind: 'words', nodes: ['a', 'b'] };
function reset(field: Field): void {
    field.value = words;
}
function first(field: Field): string {
    if(field.value.kind === 'numbers') {
        reset(field);
        const n = field.value.nodes[0];
        return String(n === undefined ? 'none' : n + 1);
    }
    return 'none';
}
console.log('before');
console.log(first({ value: { kind: 'numbers', nodes: [1, 2] } }));
