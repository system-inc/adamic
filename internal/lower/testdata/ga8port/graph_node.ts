/*
 * Part of the port of cohere's internal/format/graphql/parser.go to Adamic 0.1: a node of graphql-js's AST
 * and what its fields hold. parser.ts says how the port's nodes differ from the Go's.
 */

// Value is what a node's field holds. Text is in the output form (lexer.ts).
export type ValueType =
    | { readonly kind: 'Undefined' }
    | { readonly kind: 'Text'; readonly text: string }
    | { readonly kind: 'Flag'; readonly flag: boolean }
    | { readonly kind: 'Node'; readonly node: number }
    | { readonly kind: 'List'; readonly nodes: readonly number[] };

// Field is one of a node's properties.
export interface FieldInterface {
    readonly key: string;
    readonly value: ValueType;
}

// GraphNode is one node of graphql-js's AST: its kind, its loc's start and end, and its other fields in
// the order graphql-js writes them.
export class GraphNode {
    readonly kind: string;
    readonly start: number;
    readonly end: number;
    readonly fields: readonly FieldInterface[];

    constructor(kind: string, start: number, end: number, fields: readonly FieldInterface[]) {
        this.kind = kind;
        this.start = start;
        this.end = end;
        this.fields = fields;
    }
}
