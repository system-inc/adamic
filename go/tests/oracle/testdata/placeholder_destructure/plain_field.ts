interface N {
    readonly kind: number;
    readonly parent: N | undefined;
}
const top: N = { kind: 3, parent: undefined };
const root: N = { kind: 1, parent: top };
function parentKind(node: N): string {
    const { parent } = node;
    return parent === undefined ? 'none' : `${parent.kind}`;
}
console.log(parentKind(root));
console.log(parentKind(top));
