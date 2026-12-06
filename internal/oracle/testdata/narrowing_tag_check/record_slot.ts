// A record slot's array origin (recordReadSlotView) beside a tag-checked narrowing whose arm holds the same readonly
// string[]: the two share one contract, and the record's lie is still read through its view.
interface Options {
    target?: number;
    lib: string[];
    [option: string]: string | number | boolean | string[] | (string | number)[] | undefined;
}
type Text = { readonly kind: 'text'; readonly lines: readonly string[] };
type Empty = { readonly kind: 'empty' };
type Value = Text | Empty;
interface Field {
    value: Value;
}
function keep(field: Field): void {
    field.value = field.value;
}
function count(field: Field): number {
    if(field.value.kind === 'text') {
        keep(field);
        return field.value.lines.length;
    }
    return 0;
}
console.log(String(count({ value: { kind: 'text', lines: ['x', 'y'] } })));
const keys: string[] = ['lib', 'other'];
const key = keys[0] ?? 'other';
const alias: (string | number)[] = ['a', 1];
const opts: Options = { target: 9, lib: ['es2020'], [key]: alias };
console.log('before');
const second = opts.lib[1];
console.log('after');
