/*
 * Part of the port of cohere's internal/format/css/values/nodes.go to Adamic 0.1: a node's source range.
 * nodes.ts says what the port of that file is.
 */

import type { Position } from './position.ts';

// nodes.go: source, { start, end }.
export class Source {
    readonly start: Position;
    readonly end: Position;

    constructor(start: Position, end: Position) {
        this.start = start;
        this.end = end;
    }
}
