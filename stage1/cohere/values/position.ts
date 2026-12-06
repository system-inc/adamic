/*
 * Part of the port of cohere's internal/format/css/values/nodes.go to Adamic 0.1: a node's source position.
 * nodes.ts says what the port of that file is.
 */

// nodes.go: position, a source start or end: { line, column }. column is in UTF-16 units, the library's
// own, and is NaN where upstream computes it from an undefined variable.
export class Position {
    readonly line: number;
    readonly column: number;

    constructor(line: number, column: number) {
        this.line = line;
        this.column = column;
    }
}
