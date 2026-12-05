/*
 * Part of the port of cohere's internal/format/css/values/nodes.go to Adamic 0.1: the tree a parse returns.
 * nodes.ts says what the port of that file is.
 */

import type { ValueNode } from './nodes.ts';

// A node with its children: the tree a parse returns.
export class ValueTree {
    readonly node: ValueNode;
    readonly nodes: readonly ValueTree[];

    constructor(node: ValueNode, nodes: readonly ValueTree[]) {
        this.node = node;
        this.nodes = nodes;
    }
}
