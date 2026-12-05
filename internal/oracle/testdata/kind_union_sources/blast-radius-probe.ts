interface A {
    readonly kind: 1;
    field: number;
}
interface B {
    readonly kind: 2;
    field: number;
}
interface C {
    readonly kind: 3;
    field: number;
}
interface OtherA {
    readonly kind: 1;
    label: string;
}
function write(node: A | B | C): void {
    (node as A | B).field = 7;
    console.log(String(node.field));
}
const first: A = { kind: 1, field: 0 };
const other: OtherA = { kind: 1, label: 'other' };
console.log(other.label);
write(first);
