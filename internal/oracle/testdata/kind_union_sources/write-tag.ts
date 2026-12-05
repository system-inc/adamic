interface A {
    kind: 1;
    field: number;
}
interface B {
    kind: 3;
    field: number;
}
interface C {
    kind: 2;
    field: number;
}
type Mutable<T> = { -readonly [K in keyof T]: T[K] };
function write(node: Mutable<A | B | C>): void {
    (node as A | B).kind = 3;
    console.log(String(node.kind));
}
const node: Mutable<A> = { kind: 1, field: 0 };
write(node);
