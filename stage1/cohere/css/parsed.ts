// A parse postcss 8.5.16 finished: the parser that holds its nodes, in public byte positions.
import type { Parser } from './parser.ts';

export class Parsed {
    readonly kind = 'Parsed';
    readonly parser: Parser;
    constructor(parser: Parser) {
        this.parser = parser;
    }
}
