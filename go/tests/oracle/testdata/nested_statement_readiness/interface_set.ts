interface Node {
    kind: number;
    parent: Node;
}
function failBad(node: Node): never {
    throw new Error('bad ' + String(node.kind));
}
function tryGetImport(node: Node): Node | undefined {
    return node.kind === 2 ? node : undefined;
}
function importFrom(node: Node): Node {
    return tryGetImport(node) || failBad(node.parent);
}
const node: Node = { kind: 1, parent: undefined! };
node.parent = node;
try {
    console.log(String(importFrom(node).kind));
} catch (error) {
    console.log(error instanceof Error ? error.message : 'not an error');
}
