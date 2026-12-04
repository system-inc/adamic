// A node of the composed tree as the CSS printer reads it, from cohere/utilities.go.
import type { ObjectNode } from './object_node.ts';
import type { Tree } from './tree.ts';

export class Node {
    readonly tree: Tree;
    readonly index: number;
    constructor(tree: Tree, index: number) {
        this.tree = tree;
        this.index = index;
    }
    data(): ObjectNode {
        return this.tree.maybe(this.index);
    }
    type(): string {
        return this.data().type();
    }
    string(key: string): string {
        return this.data().string(key);
    }
    has(key: string): boolean {
        return this.data().keys.includes(key);
    }
    child(key: string): Node {
        return new Node(this.tree, this.data().object(key));
    }
    list(key: string): number[] {
        return this.data().list(key);
    }
    truth(key: string): boolean {
        const objectNode = this.data();
        return (
            objectNode.booleans.get(key) === true ||
            objectNode.string(key) !== '' ||
            objectNode.objects.has(key) ||
            objectNode.lists.has(key) ||
            objectNode.number(key) !== 0
        );
    }
    raw(key: string): string {
        return this.child('raws').string(key);
    }
    start(): number {
        return this.child('source').data().number('startOffset');
    }
    end(): number {
        return this.child('source').data().number('endOffset');
    }
    line(): number {
        return this.child('source').child('start').data().number('line');
    }
}
