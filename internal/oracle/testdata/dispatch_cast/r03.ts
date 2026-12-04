enum Kind {
    A,
    B,
}
interface NodeA {
    readonly kind: Kind.A;
    readonly a: string;
}
interface NodeB {
    readonly kind: Kind.B;
    readonly b: number;
}
type Node = NodeA | NodeB;
type Fn<T> = (node: T) => string;
type NodeOf<K extends Kind> = Extract<Node, { kind: K }>;
const table: { [K in Kind]: Fn<NodeOf<K>> } = {
    [Kind.A]: (node: NodeA) => `a:${node.a.toUpperCase()}`,
    [Kind.B]: (node: NodeB) => `b:${String(node.b + 1)}`,
};
let flips = 0;
const shifty = {
    get kind(): Kind.A {
        return (flips++ === 0 ? Kind.A : Kind.B) as Kind.A;
    },
    a: 'x',
};
function visit(node: Node): string {
    const fn = (table as Record<Kind, Fn<any>>)[node.kind];
    return fn === undefined ? 'none' : fn(node);
}
console.log(visit(shifty));
