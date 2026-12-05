/*
 * Part of the port of cohere's internal/format/css/values/nodes.go to Adamic 0.1: a node's raws.
 * nodes.ts says what the port of that file is.
 */

// nodes.go: newRaws, Node's `this.raws = { before: "", after: "" }`. quote is the key the parser's
// string adds; undefined where it doesn't.
export class Raws {
    before = '';
    after = '';
    quote: string | undefined = undefined;
}
