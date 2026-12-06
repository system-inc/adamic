// Cohere's postcss 8.5.16 parse: a text's nodes in public byte positions, or the error that refused it.
import { Input } from './input.ts';
import { Parsed } from './parsed.ts';
import { Parser } from './parser.ts';
import { Refused } from './refused.ts';

export function parse(text: string, scss = false): Parsed | Refused {
    try {
        const parser = new Parser(new Input(text), scss);
        parser.parse();
        parser.toBytePositions();
        return new Parsed(parser);
    }
    catch(error) {
        if(error instanceof Error) {
            return new Refused(error.message);
        }
        throw error;
    }
}
