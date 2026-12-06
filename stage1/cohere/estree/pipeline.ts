import { referenceError } from './sourceReferences.ts';
import { syntaxError } from './sourceValidation.ts';
import { externalModule } from '../../typescript/parser/nodes.ts';
import { panic } from 'adamic';
import { Parser } from './sourceParser.ts';
import { Converter } from './convert.ts';
import { collectComments } from './comments.ts';
import { Postprocessor, mergeComments } from './postprocess.ts';
import { dump, written } from './protocol.ts';

// ReadingInterface is one reading of a file: its answer, or the refusal that stopped it, the other empty.
interface ReadingInterface {
    refusal: string;
    answer: string;
}

function refused(refusal: string): ReadingInterface {
    return { refusal, answer: '' };
}

// read converts a parsed file and prints its answer, or says why the file is refused.
function read(text: string, convertedText: string, babel: boolean, parser: Parser, root: number): ReadingInterface {
    if(parser.diagnostics.length > 0) {
        const diagnostic = parser.diagnostics[0] ?? panic('missing diagnostic');
        return refused(`ESTree parser diagnostic ${diagnostic.code} at ${diagnostic.start}: ${diagnostic.message}`);
    }
    if(parser.scanner.errors.length > 0) {
        return refused('ESTree scanner diagnostic');
    }
    const syntax = syntaxError(parser.nodes);
    if(syntax !== '') {
        return refused(`ESTree parser: ${syntax}`);
    }
    const converter = new Converter(parser, convertedText);
    converter.babel = babel;
    for(let id = 0; id < parser.nodes.length; id++) {
        if(parser.nodes[id]?.kind === 'Decorator' && (converter.parents[id] ?? -1) < 0) {
            return refused('ESTree unattached decorator');
        }
    }
    const comments = mergeComments(converter.arena, collectComments(converter, root));
    const reference = referenceError(convertedText, converter.arena, comments);
    if(reference !== '') {
        return refused(`ESTree parser: ${reference}`);
    }
    if(babel) {
        for(const id of comments) {
            const comment = converter.arena.node(id);
            if(
                comment.type === 'Block' &&
                comment.string('value').startsWith('*') &&
                /@(?:type|satisfies)\b/.test(comment.string('value'))
            ) {
                converter.typeCastEnds.push(comment.end);
            }
        }
    }
    const program = converter.convert(root);
    const processor = new Postprocessor(converter.arena, text, comments, converter.offsets);
    const result = processor.program(program);
    if(babel) {
        const stack = [result];
        while(stack.length > 0) {
            const id = stack.pop() ?? -1;
            const node = converter.arena.node(id);
            if(node.type.startsWith('TS')) {
                return refused(
                    `${parser.path}: ${node.type} at byte ${node.start} is TypeScript syntax, which the babel parser does not read`,
                );
            }
            const children = converter.arena.children(id);
            for(let index = children.length - 1; index >= 0; index--) {
                stack.push(children[index] ?? -1);
            }
        }
    }
    const parts = [dump(converter.arena, result)];
    for(const comment of comments) {
        parts.push('comment\n');
        parts.push(dump(converter.arena, comment));
    }
    parts.push(`stripped ${written(processor.stripped.text())}\n`);
    return { refusal: '', answer: parts.join('') };
}

export function answer(path: string, text: string): string {
    if(text.includes('\ufffd')) {
        return panic('ESTree cannot recover original UTF-8 bytes from replacement-decoded input');
    }
    const file = path.toLowerCase();
    const babel = file.endsWith('.js') || file.endsWith('.mjs') || file.endsWith('.cjs') || file.endsWith('.jsx');
    if(
        !babel &&
        !file.endsWith('.ts') &&
        !file.endsWith('.mts') &&
        !file.endsWith('.cts') &&
        !file.endsWith('.a') &&
        !file.endsWith('.tsx')
    ) {
        return panic('unrecognized ESTree source extension');
    }
    const convertedText = text.startsWith('#!') ? `//${text.slice(2)}` : text;
    const jsx = babel || file.endsWith('.tsx');
    const declaration = ['.d.ts', '.d.mts', '.d.cts'].some((suffix) => file.endsWith(suffix));
    /*
     * Prettier reads a .ts or .tsx file as a module first, and as commonjs only when that throws (cohere's
     * estree.ParseTypeScriptFrom). The module reading parses top-level statements in an await context, so a file with
     * no import or export still reads `await\nx` as an await of x. A babel file keeps TypeScript's own detection,
     * reparsed in an await context only when its imports and exports make it a module, and a declaration file is never
     * reparsed.
     */
    let parser = new Parser(convertedText, path);
    parser.jsx = jsx;
    parser.awaitContext = !babel && !declaration;
    let root = parser.file();
    const detectedModule = !declaration && externalModule(parser.nodes, root);
    if(babel && detectedModule) {
        parser = new Parser(convertedText, path);
        parser.jsx = jsx;
        parser.awaitContext = true;
        root = parser.file();
    }
    const reading = read(text, convertedText, babel, parser, root);
    // Only a file that is a module because it was read as one, and that names await, reads otherwise as commonjs; any
    // other refusal would come again the same way. A file refused both ways is refused with the module reading's
    // refusal, the one Prettier reports.
    if(reading.refusal === '' || babel || declaration || detectedModule || !text.includes('await')) {
        return reading.refusal === '' ? reading.answer : panic(reading.refusal);
    }
    const commonJs = new Parser(convertedText, path);
    commonJs.jsx = jsx;
    const commonJsReading = read(text, convertedText, babel, commonJs, commonJs.file());
    return commonJsReading.refusal === '' ? commonJsReading.answer : panic(reading.refusal);
}
