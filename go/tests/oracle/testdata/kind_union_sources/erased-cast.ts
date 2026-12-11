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
interface D extends Base {
    readonly kind: 4;
}
interface Both extends Base {
    readonly kind: 1 | 2;
    field: number;
}
function wide(node: Base): void {
    const checked = node as A | B | D;
    console.log(String(checked.kind));
}
function write(node: Both): void {
    (node as A | B).field = 7;
    console.log(String(node.field));
}
const node: Both = { kind: 1, field: 0 };
wide(node);
write(node);
