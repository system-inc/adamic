// Cohere's postcss 8.5.16 parser. Token arrays are copied where upstream slices.
import { panic } from 'adamic';
import type { Input } from './input.ts';
import { CssNode } from './nodes.ts';
import { RawValue } from './raw_value.ts';
import { Token } from './token.ts';
import { Tokenizer } from './tokenize.ts';

function tokenString(tokens: readonly Token[], from = 0, to: number = tokens.length): string {
    const parts: string[] = [];
    for(let index = from; index < to; index++) {
        parts.push((tokens[index] ?? panic('missing token')).value);
    }
    return parts.join('');
}
function lastPosition(tokens: readonly Token[]): number {
    for(let index = tokens.length - 1; index >= 0; index--) {
        const pos = (tokens[index] ?? panic('missing token')).endOrStart();
        if(pos > 0) {
            return pos;
        }
    }
    return -1;
}
// trailingSpaces is how many of tokens' last tokens are spaces, and comments too unless comments is false:
// the ones postcss's spacesAndCommentsFromEnd takes off a list and returns. Callers here slice them off.
function trailingSpaces(tokens: readonly Token[], comments = true): number {
    let count = 0;
    for(;;) {
        const last = tokens[tokens.length - 1 - count];
        if(last === undefined || (last.kind !== 'space' && !(comments && last.kind === 'comment'))) {
            return count;
        }
        count++;
    }
}
// leadingSpaces is how many of tokens' first tokens are spaces or comments: the ones postcss's
// spacesAndCommentsFromStart takes off a list and returns. Callers here slice them off.
function leadingSpaces(tokens: readonly Token[]): number {
    let count = 0;
    for(;;) {
        const first = tokens[count];
        if(first === undefined || (first.kind !== 'space' && first.kind !== 'comment')) {
            return count;
        }
        count++;
    }
}
export class Parser {
    readonly input: Input;
    readonly tokenizer: Tokenizer;
    readonly scss: boolean;
    readonly nodes: CssNode[] = [];
    current = 0;
    spaces = '';
    semicolon = false;
    constructor(input: Input, scss = false) {
        this.scss = scss;
        this.input = input;
        this.tokenizer = new Tokenizer(input, scss);
        const root = new CssNode('root');
        root.start = input.position(0);
        root.mark('source');
        this.nodes.push(root);
    }
    node(index: number): CssNode {
        return this.nodes[index] ?? panic('missing CSS node');
    }
    init(type: string, offset: number): number {
        const node = new CssNode(type);
        const index = this.nodes.length;
        node.parent = this.current;
        node.start = this.input.position(offset);
        node.mark('source');
        node.rawStrings.set('before', this.spaces);
        this.spaces = '';
        this.node(this.current).children.push(index);
        this.nodes.push(node);
        if(type !== 'comment') {
            this.semicolon = false;
        }
        return index;
    }
    /** @mutates node the parser ends a node it built, increment units past offset */
    finish(node: CssNode, offset: number, increment = 1): void {
        node.end = this.input.position(offset);
        node.end.offset += increment;
    }
    unknown(tokens: readonly Token[]): void {
        const first = tokens[0] ?? panic('missing unknown token');
        throw new Error(this.input.error(`Unknown word ${first.value}`, first.start, first.start + first.value.length));
    }
    /** @mutates node the parser records prop's cleaned and raw value on a node it built */
    raw(node: CssNode, prop: string, tokens: readonly Token[], customProperty = false): void {
        let value = '';
        let clean = true;
        for(let index = 0; index < tokens.length; index++) {
            const current = tokens[index] ?? panic('missing raw token');
            if(current.kind === 'space' && index === tokens.length - 1 && !customProperty) {
                clean = false;
            }
            else if(current.kind === 'comment') {
                const previous = index > 0 ? (tokens[index - 1] ?? panic('missing previous')).kind : 'empty';
                const next = index + 1 < tokens.length ? (tokens[index + 1] ?? panic('missing next')).kind : 'empty';
                if(previous !== 'empty' && previous !== 'space' && next !== 'empty' && next !== 'space') {
                    if(value.endsWith(',')) {
                        clean = false;
                    }
                    else {
                        value += current.value;
                    }
                }
                else {
                    clean = false;
                }
            }
            else {
                value += current.value;
            }
        }
        if(!clean) {
            const original = tokenString(tokens);
            const raw = new RawValue(original, value);
            if(this.scss) {
                let rewritten = '';
                for(const token of tokens) {
                    rewritten +=
                        token.kind === 'comment' && token.inline
                            ? `/*${token.value.slice(2).replace(/(\*\/|\/\*)/g, '*//*')}*/`
                            : token.value;
                }
                raw.raw = rewritten;
                if(original !== rewritten) {
                    raw.scss = original;
                }
            }
            node.rawValues.set(prop, raw);
        }
        node.set(prop, value);
    }
    colon(tokens: readonly Token[]): number {
        let brackets = 0;
        let previous: Token | undefined;
        for(let index = 0; index < tokens.length; index++) {
            const token = tokens[index] ?? panic('missing colon token');
            if(token.kind === '(') {
                brackets++;
            }
            if(token.kind === ')') {
                brackets--;
            }
            if(brackets === 0 && token.kind === ':') {
                if(previous === undefined) {
                    throw new Error(this.input.error('Double colon', token.start, token.start + token.value.length));
                }
                else if(previous.kind === 'word' && previous.value === 'progid') {
                    continue;
                }
                else {
                    return index;
                }
            }
            previous = token;
        }
        return -1;
    }
    missedSemicolon(tokens: readonly Token[]): void {
        const colon = this.colon(tokens);
        if(colon < 0) {
            return;
        }
        let found = 0;
        let token = new Token('', '', 0, 0);
        for(let index = colon - 1; index >= 0; index--) {
            token = tokens[index] ?? panic('missing preceding token');
            if(token.kind !== 'space') {
                found++;
                if(found === 2) {
                    break;
                }
            }
        }
        throw new Error(this.input.error('Missed semicolon', token.kind === 'word' ? token.end + 1 : token.start));
    }
    decl(tokens: readonly Token[], customProperty: boolean): void {
        const node = this.node(this.init('decl', (tokens[0] ?? panic('missing declaration')).start));
        const last = tokens[tokens.length - 1] ?? panic('missing declaration end');
        if(last.kind === ';') {
            this.semicolon = true;
        }
        // The declaration's tokens without the semicolon ending it.
        const declaration = last.kind === ';' ? tokens.slice(0, -1) : tokens;
        let offset = last.endOrStart();
        if(offset <= 0) {
            offset = lastPosition(declaration);
        }
        this.finish(node, offset);
        let start = 0;
        while((declaration[start] ?? panic('missing property token')).kind !== 'word') {
            if(start === declaration.length - 1) {
                this.unknown([declaration[start] ?? panic('missing token')]);
            }
            start++;
        }
        node.rawStrings.set('before', node.raw('before') + tokenString(declaration, 0, start));
        node.start = this.input.position((declaration[start] ?? panic('missing property start')).start);
        const propStart = start;
        while(start < declaration.length) {
            const partKind = (declaration[start] ?? panic('missing property part')).kind;
            if(partKind === ':' || partKind === 'space' || partKind === 'comment') {
                break;
            }
            start++;
        }
        node.set('prop', tokenString(declaration, propStart, start));
        const betweenStart = start;
        while(start < declaration.length) {
            const token = declaration[start] ?? panic('missing colon part');
            start++;
            if(token.kind === ':') {
                break;
            }
            if(token.kind === 'word' && /\w/.test(token.value)) {
                this.unknown([token]);
            }
        }
        node.rawStrings.set('between', tokenString(declaration, betweenStart, start));
        const prop = node.get('prop');
        if(prop[0] === '_' || prop[0] === '*') {
            node.rawStrings.set('before', node.raw('before') + prop.slice(0, 1));
            node.set('prop', prop.slice(1));
        }
        const firstSpacesStart = start;
        while(start < declaration.length) {
            const valueKind = (declaration[start] ?? panic('missing value part')).kind;
            if(valueKind !== 'space' && valueKind !== 'comment') {
                break;
            }
            start++;
        }
        let firstSpaces = declaration.slice(firstSpacesStart, start);
        let values = declaration.slice(start);
        for(let index = values.length - 1; index >= 0; index--) {
            const token = values[index] ?? panic('missing important token');
            const lowered = token.value.toLowerCase();
            if(lowered === '!important') {
                node.booleans.set('important', true);
                node.mark('important');
                let text = tokenString(values, index);
                const kept = values.slice(0, index);
                const spaces = trailingSpaces(kept, false);
                text = tokenString(kept, kept.length - spaces) + text;
                values = kept.slice(0, kept.length - spaces);
                if(text !== ' !important') {
                    node.rawStrings.set('important', text);
                }
                break;
            }
            else if(lowered === 'important') {
                const cache = values.slice();
                let text = '';
                for(let cursor = index; cursor > 0; cursor--) {
                    const cachedKind = (cache[cursor] ?? panic('missing important part')).kind;
                    if(text.trim().startsWith('!') && cachedKind !== 'space') {
                        break;
                    }
                    text = (cache.pop() ?? panic('missing cached token')).value + text;
                }
                if(text.trim().startsWith('!')) {
                    node.booleans.set('important', true);
                    node.mark('important');
                    node.rawStrings.set('important', text);
                    values = cache;
                }
            }
            if(token.kind !== 'space' && token.kind !== 'comment') {
                break;
            }
        }
        let hasWord = false;
        for(const token of values) {
            if(token.kind !== 'space' && token.kind !== 'comment') {
                hasWord = true;
                break;
            }
        }
        if(hasWord) {
            node.rawStrings.set('between', node.raw('between') + tokenString(firstSpaces));
            firstSpaces = [];
        }
        this.raw(node, 'value', firstSpaces.concat(values), customProperty);
        if(node.get('value').includes(':') && !customProperty) {
            this.missedSemicolon(values);
        }
    }
    comment(token: Token): void {
        const node = this.node(this.init('comment', token.start));
        this.finish(node, token.endOrStart());
        const text = token.inline ? token.value.slice(2) : token.value.slice(2, -2);
        if(token.inline) {
            node.rawBooleans.set('inline', true);
        }
        if(text.trim() === '') {
            node.set('text', '');
            node.rawStrings.set('left', text);
            node.rawStrings.set('right', '');
        }
        else {
            const left = text.trimStart();
            const trimmed = left.trimEnd();
            node.set('text', token.inline ? trimmed.replace(/(\*\/|\/\*)/g, '*//*') : trimmed);
            if(token.inline) {
                node.rawStrings.set('text', trimmed);
            }
            node.rawStrings.set('left', text.slice(0, text.length - left.length));
            node.rawStrings.set('right', left.slice(trimmed.length));
        }
    }
    end(token: Token): void {
        const node = this.node(this.current);
        if(node.keys.includes('nodes') && node.children.length > 0) {
            node.rawBooleans.set('semicolon', this.semicolon);
        }
        this.semicolon = false;
        node.rawStrings.set('after', node.raw('after') + this.spaces);
        this.spaces = '';
        if(node.parent >= 0) {
            this.finish(node, token.start);
            this.current = node.parent;
        }
        else {
            throw new Error(this.input.error('Unexpected }', token.start, token.start + 1));
        }
    }
    nestedRule(tokens: readonly Token[]): void {
        // The declaration's tokens, the opening brace left out, taken off the front as they are read.
        let rest = tokens.slice(0, -1);
        const index = this.init('decl', (rest[0] ?? panic('missing nested property')).start);
        const node = this.node(index);
        // NestedDeclaration creates isNested and nodes before Parser.init sets source.
        node.keys.pop();
        node.booleans.set('isNested', true);
        node.mark('isNested');
        node.mark('nodes');
        node.mark('source');
        for(let position = rest.length - 1; position >= 0; position--) {
            const last = rest[position] ?? panic('missing nested end');
            if(last.kind !== 'space') {
                this.finish(node, last.endOrStart());
                break;
            }
        }
        while(rest.length > 0 && (rest[0] ?? panic('missing nested token')).kind !== 'word') {
            node.rawStrings.set('before', node.raw('before') + (rest[0] ?? panic('missing nested prefix')).value);
            rest.splice(0, 1);
        }
        if(rest.length === 0) {
            throw new Error(`{"notCssSyntaxError":"TypeError: Cannot read properties of undefined (reading '0')"}`);
        }
        node.start = this.input.position((rest[0] ?? panic('missing nested start')).start);
        let prop = '';
        while(rest.length > 0) {
            const token = rest[0] ?? panic('missing nested property part');
            if(token.kind === ':' || token.kind === 'space' || token.kind === 'comment') {
                break;
            }
            prop += token.value;
            rest.splice(0, 1);
        }
        node.set('prop', prop);
        let between = '';
        while(rest.length > 0) {
            const token = rest[0] ?? panic('missing nested colon');
            rest.splice(0, 1);
            between += token.value;
            if(token.kind === ':') {
                break;
            }
        }
        if(prop[0] === '_' || prop[0] === '*') {
            node.rawStrings.set('before', node.raw('before') + prop.slice(0, 1));
            node.set('prop', prop.slice(1));
        }
        const leading = leadingSpaces(rest);
        node.rawStrings.set('between', between + tokenString(rest, 0, leading));
        rest = rest.slice(leading);
        for(let position = rest.length - 1; position > 0; position--) {
            const token = rest[position] ?? panic('missing nested important');
            if(token.value === '!important') {
                node.booleans.set('important', true);
                node.mark('important');
                let text = tokenString(rest, position);
                const kept = rest.slice(0, position);
                const spaces = trailingSpaces(kept, false);
                text = tokenString(kept, kept.length - spaces) + text;
                rest = kept.slice(0, kept.length - spaces);
                if(text !== ' !important') {
                    node.rawStrings.set('important', text);
                }
                break;
            }
            else if(token.value === 'important') {
                const cache = rest.slice();
                let text = '';
                for(let cursor = position; cursor > 0; cursor--) {
                    const cachedKind = (cache[cursor] ?? panic('missing nested important part')).kind;
                    if(text.trim().startsWith('!') && cachedKind !== 'space') {
                        break;
                    }
                    text = (cache.pop() ?? panic('missing nested cached token')).value + text;
                }
                if(text.trim().startsWith('!')) {
                    node.booleans.set('important', true);
                    node.mark('important');
                    node.rawStrings.set('important', text);
                    rest = cache;
                }
            }
            if(token.kind !== 'space' && token.kind !== 'comment') {
                break;
            }
        }
        this.raw(node, 'value', rest);
        if(node.get('value').includes(':')) {
            this.missedSemicolon(rest);
        }
        this.current = index;
    }
    rule(tokens: readonly Token[]): void {
        if(this.scss) {
            let colon = false;
            let brackets = 0;
            let value = '';
            for(const token of tokens) {
                if(colon) {
                    if(token.kind !== 'comment' && token.kind !== '{') {
                        value += token.value;
                    }
                }
                else if(token.kind === 'space' && token.value.includes('\n')) {
                    break;
                }
                else if(token.kind === '(') {
                    brackets++;
                }
                else if(token.kind === ')') {
                    brackets--;
                }
                else if(brackets === 0 && token.kind === ':') {
                    colon = true;
                }
            }
            if(colon && value.trim() !== '' && !/^[#:A-Za-z-]/.test(value)) {
                this.nestedRule(tokens);
                return;
            }
        }
        // The selector's tokens, the opening brace left out.
        const selector = tokens.slice(0, -1);
        const node = this.node(this.init('rule', (selector[0] ?? panic('missing selector')).start));
        const between = trailingSpaces(selector);
        node.rawStrings.set('between', tokenString(selector, selector.length - between));
        this.raw(node, 'selector', selector.slice(0, selector.length - between));
        this.current = this.nodes.length - 1;
    }
    emptyRule(token: Token): void {
        this.current = this.init('rule', token.start);
        const node = this.node(this.current);
        node.set('selector', '');
        node.rawStrings.set('between', '');
    }
    freeSemicolon(token: Token): void {
        this.spaces += token.value;
        const current = this.node(this.current);
        if(current.keys.includes('nodes') && current.children.length > 0) {
            const prev = this.node(current.children[current.children.length - 1] ?? panic('missing previous node'));
            if(prev.type === 'rule' && prev.raw('ownSemicolon') === '') {
                prev.rawStrings.set('ownSemicolon', this.spaces);
                this.spaces = '';
                this.finish(prev, token.start, prev.raw('ownSemicolon').length);
            }
        }
    }
    atrule(atWord: Token): void {
        let at = atWord;
        if(this.scss) {
            let name = at.value;
            let previous = at;
            while(!this.tokenizer.endOfFile()) {
                const next = this.tokenizer.nextToken() ?? panic('missing joined at-rule token');
                if(next.kind === 'word' && next.start === previous.end + 1) {
                    name += next.value;
                    previous = next;
                }
                else {
                    this.tokenizer.back(next);
                    break;
                }
            }
            at = new Token('at-word', name, at.start, previous.end);
        }
        // AtRule's name precedes source in its own property order.
        const index = this.init('atrule', at.start);
        const node = this.node(index);
        node.keys.pop();
        node.set('name', at.value.slice(1));
        node.mark('source');
        if(node.get('name') === '') {
            throw new Error(this.input.error('At-rule without name', at.start, at.start + at.value.length));
        }
        const params: Token[] = [];
        const brackets: string[] = [];
        let last = false;
        let open = false;
        while(!this.tokenizer.endOfFile()) {
            const token = this.tokenizer.nextToken() ?? panic('missing at-rule token');
            if(token.kind === '(' || token.kind === '[') {
                brackets.push(token.kind === '(' ? ')' : ']');
            }
            else if(token.kind === '{' && brackets.length > 0) {
                brackets.push('}');
            }
            else if(brackets.length > 0 && token.kind === brackets[brackets.length - 1]) {
                brackets.pop();
            }
            if(brackets.length === 0) {
                if(token.kind === ';') {
                    this.finish(node, token.start);
                    this.semicolon = true;
                    break;
                }
                else if(token.kind === '{') {
                    open = true;
                    break;
                }
                else if(token.kind === '}') {
                    let shift = params.length - 1;
                    while(shift >= 0 && (params[shift] ?? panic('missing param')).kind === 'space') {
                        shift--;
                    }
                    if(shift >= 0) {
                        this.finish(node, (params[shift] ?? panic('missing final param')).endOrStart());
                    }
                    this.end(token);
                    break;
                }
                else {
                    params.push(token);
                }
            }
            else {
                params.push(token);
            }
            if(this.tokenizer.endOfFile()) {
                last = true;
                break;
            }
        }
        const trailing = trailingSpaces(params);
        node.rawStrings.set('between', tokenString(params, params.length - trailing));
        params.splice(params.length - trailing, trailing);
        if(params.length > 0) {
            const leading = leadingSpaces(params);
            node.rawStrings.set('afterName', tokenString(params, 0, leading));
            params.splice(0, leading);
            this.raw(node, 'params', params);
            if(last) {
                this.finish(node, (params[params.length - 1] ?? panic('missing params end')).endOrStart());
                this.spaces = node.raw('between');
                node.rawStrings.set('between', '');
            }
        }
        else {
            node.rawStrings.set('afterName', '');
            node.set('params', '');
        }
        if(open) {
            node.mark('nodes');
            this.current = index;
        }
    }
    other(start: Token): void {
        let end = false;
        let colon = false;
        let bracket: Token | undefined;
        const brackets: string[] = [];
        const custom = start.value.startsWith('--');
        const tokens: Token[] = [];
        let token: Token | undefined = start;
        while(token !== undefined) {
            tokens.push(token);
            if(token.kind === '(' || token.kind === '[') {
                bracket ??= token;
                brackets.push(token.kind === '(' ? ')' : ']');
            }
            else if(custom && colon && token.kind === '{') {
                bracket ??= token;
                brackets.push('}');
            }
            else if(brackets.length === 0) {
                if(token.kind === ';') {
                    if(colon) {
                        this.decl(tokens, custom);
                        return;
                    }
                    break;
                }
                else if(token.kind === '{') {
                    this.rule(tokens);
                    return;
                }
                else if(token.kind === '}') {
                    this.tokenizer.back(tokens.pop() ?? panic('missing close token'));
                    end = true;
                    break;
                }
                else if(token.kind === ':') {
                    colon = true;
                }
            }
            else if(token.kind === brackets[brackets.length - 1]) {
                brackets.pop();
                if(brackets.length === 0) {
                    bracket = undefined;
                }
            }
            token = this.tokenizer.nextToken();
        }
        if(this.tokenizer.endOfFile()) {
            end = true;
        }
        if(brackets.length > 0) {
            const opened = bracket ?? panic('missing open bracket');
            throw new Error(this.input.error('Unclosed bracket', opened.start, opened.start + 1));
        }
        if(end && colon) {
            if(!custom) {
                while(tokens.length > 0) {
                    const lastKind = (tokens[tokens.length - 1] ?? panic('missing end token')).kind;
                    if(lastKind !== 'space' && lastKind !== 'comment') {
                        break;
                    }
                    this.tokenizer.back(tokens.pop() ?? panic('missing whitespace token'));
                }
            }
            this.decl(tokens, custom);
        }
        else {
            this.unknown(tokens);
        }
    }
    parse(): void {
        while(!this.tokenizer.endOfFile()) {
            const token = this.tokenizer.nextToken() ?? panic('missing parse token');
            switch(token.kind) {
                case 'space':
                    this.spaces += token.value;
                    break;
                case ';':
                    this.freeSemicolon(token);
                    break;
                case '}':
                    this.end(token);
                    break;
                case 'comment':
                    this.comment(token);
                    break;
                case 'at-word':
                    this.atrule(token);
                    break;
                case '{':
                    this.emptyRule(token);
                    break;
                default:
                    this.other(token);
            }
        }
        const current = this.node(this.current);
        if(current.parent >= 0) {
            throw new Error(this.input.error('Unclosed block', (current.start ?? panic('missing block start')).offset));
        }
        if(current.keys.includes('nodes') && current.children.length > 0) {
            current.rawBooleans.set('semicolon', this.semicolon);
        }
        current.rawStrings.set('after', current.raw('after') + this.spaces);
        this.finish(this.node(0), this.tokenizer.pos, 0);
    }
    // toBytePositions crosses every node's positions from tokenizer units to public byte positions, as Go's
    // toEstree does, once the parse is done.
    toBytePositions(): void {
        for(const node of this.nodes) {
            if(node.start !== undefined) {
                node.start.offset = this.input.byteOffset(node.start.offset);
            }
            if(node.end !== undefined) {
                node.end.offset = this.input.byteOffset(node.end.offset);
            }
            if(node.start !== undefined && node.end !== undefined) {
                node.range[0] = node.start.offset;
                node.range[1] = node.end.offset;
            }
        }
    }
}
