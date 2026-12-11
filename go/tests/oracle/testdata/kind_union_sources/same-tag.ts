interface Base {
    readonly kind: number;
}
interface A extends Base {
    readonly kind: 1;
    field: number;
}
interface B extends Base {
    readonly kind: 2;
    field: number;
}
interface C extends Base {
    readonly kind: 3;
    field: number;
}
interface D extends Base {
    readonly kind: 4;
}
interface OtherA {
    readonly kind: 1;
    label: string;
}
type Mutable<T> = { -readonly [K in keyof T]: T[K] };
function wide(node: Base): void {
    const checked = node as A | B | D;
    console.log(String(checked.kind));
}
function write(node: Mutable<A | B | C>, value: number): void {
    (node as A | B).field = value;
    console.log(String(node.field));
}
const node: Mutable<A> = { kind: 1, field: 0 };
wide(node);
write(node, 7);
