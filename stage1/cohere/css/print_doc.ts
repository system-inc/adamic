// The CSS-used subset of cohere's document IR and printer. Links are arena handles.
import { panic } from 'adamic';
import { repeatText } from './convert.ts';
import { DocNode } from './doc_node.ts';
type CommandType = { readonly doc: number; readonly indent: number; readonly flat: boolean; readonly offset: number };
function command(doc: number, indent: number, flat: boolean, offset = 0): CommandType {
    return { doc, indent, flat, offset };
}
function emptyParts(): number[] {
    const parts: number[] = [];
    return parts;
}
function emptyCommands(): CommandType[] {
    const commands: CommandType[] = [];
    return commands;
}
export class Documents {
    readonly nodes: DocNode[] = [];
    add(kind: string, parts: number[] = emptyParts(), text = '', broken = false): number {
        const index = this.nodes.length;
        this.nodes.push(new DocNode(kind, parts, text, broken));
        return index;
    }
    at(index: number): DocNode {
        return this.nodes[index] ?? panic('missing document');
    }
    text(value: string): number {
        return this.add('text', emptyParts(), value);
    }
    concat(parts: number[]): number {
        return this.add('concat', parts);
    }
    group(content: number, broken = false): number {
        return this.add('group', [content], '', broken);
    }
    indent(content: number): number {
        return this.add('indent', [content]);
    }
    dedent(content: number): number {
        return this.add('dedent', [content]);
    }
    fill(parts: number[]): number {
        return this.add('fill', parts);
    }
    line(): number {
        return this.add('line');
    }
    soft(): number {
        return this.add('soft');
    }
    hard(): number {
        return this.concat([this.add('hard'), this.add('break')]);
    }
    literal(): number {
        return this.add('literal');
    }
    ifBreak(content: number): number {
        return this.add('if', [content, this.text('')]);
    }
    suffix(content: number): number {
        return this.add('suffix', [content]);
    }
    boundary(): number {
        return this.add('boundary');
    }
    join(separator: number, parts: number[]): number {
        const joined: number[] = [];
        for(const part of parts) {
            if(joined.length > 0) joined.push(separator);
            joined.push(part);
        }
        return this.concat(joined);
    }
    removeLines(index: number): number {
        const docNode = this.at(index);
        if(docNode.kind === 'line') return this.text(' ');
        if(docNode.kind === 'soft' || docNode.kind === 'if')
            return docNode.kind === 'if' ? this.removeLines(docNode.parts[1] ?? 0) : this.text('');
        const parts: number[] = emptyParts();
        for(const part of docNode.parts) parts.push(this.removeLines(part));
        return this.add(docNode.kind, parts, docNode.text, docNode.broken);
    }
    propagate(index: number): boolean {
        const docNode = this.at(index);
        let broken = docNode.kind === 'break';
        for(const part of docNode.parts) {
            if(this.propagate(part)) broken = true;
        }
        if(docNode.kind === 'group') {
            docNode.broken ||= broken;
            return docNode.broken;
        }
        return broken;
    }
    fits(
        next: CommandType,
        rest: readonly CommandType[],
        available: number,
        suffixPending: boolean,
        mustFlat: boolean,
    ): boolean {
        let remaining = available;
        let suffix = suffixPending;
        const stack: CommandType[] = [next];
        let ri = rest.length;
        let pending = false;
        while(remaining >= 0) {
            if(stack.length === 0) {
                if(ri === 0) return true;
                ri--;
                stack.push(rest[ri] ?? panic('fit rest'));
                continue;
            }
            const current = stack.pop() ?? panic('fit command');
            const docNode = this.at(current.doc);
            if(docNode.kind === 'text') {
                if(docNode.text !== '') {
                    if(pending) {
                        remaining--;
                        pending = false;
                    }
                    remaining -= docNode.width();
                }
            }
            else if(docNode.kind === 'group') {
                if(mustFlat && docNode.broken) return false;
                stack.push(command(docNode.parts[0] ?? 0, 0, current.flat && !docNode.broken));
            }
            else if(
                docNode.kind === 'line' ||
                docNode.kind === 'soft' ||
                docNode.kind === 'hard' ||
                docNode.kind === 'literal'
            ) {
                if(!current.flat || docNode.kind === 'hard' || docNode.kind === 'literal') return true;
                if(docNode.kind === 'line') pending = true;
            }
            else if(docNode.kind === 'suffix') suffix = true;
            else if(docNode.kind === 'boundary') {
                if(suffix) return false;
            }
            else if(docNode.kind === 'if')
                stack.push(command(docNode.parts[current.flat ? 1 : 0] ?? 0, 0, current.flat));
            else if(docNode.kind !== 'break') {
                for(
                    let index = docNode.parts.length - 1;
                    index >= (docNode.kind === 'fill' ? current.offset : 0);
                    index--
                )
                    stack.push(command(docNode.parts[index] ?? 0, 0, current.flat));
            }
        }
        return false;
    }
    print(root: number, width: number, tabWidth: number, tabs: boolean): string {
        this.propagate(root);
        const stack: CommandType[] = [command(root, 0, false)];
        const suffix: CommandType[] = [];
        let result = '';
        let column = 0;
        let remeasure = false;
        while(stack.length > 0) {
            const current = stack.pop() ?? panic('print command');
            const docNode = this.at(current.doc);
            if(docNode.kind === 'text') {
                result += docNode.text;
                if(stack.length > 0) column += docNode.width();
            }
            else if(docNode.kind === 'indent' || docNode.kind === 'dedent')
                stack.push(
                    command(
                        docNode.parts[0] ?? 0,
                        Math.max(0, current.indent + (docNode.kind === 'indent' ? 1 : -1)),
                        current.flat,
                    ),
                );
            else if(docNode.kind === 'group') {
                let flat = current.flat && !remeasure && !docNode.broken;
                if(!current.flat || remeasure) {
                    remeasure = false;
                    flat =
                        !docNode.broken &&
                        this.fits(
                            command(docNode.parts[0] ?? 0, current.indent, true),
                            stack,
                            width - column,
                            suffix.length > 0,
                            false,
                        );
                }
                stack.push(command(docNode.parts[0] ?? 0, current.indent, flat));
            }
            else if(docNode.kind === 'fill') {
                const length = docNode.parts.length - current.offset;
                if(length > 0) {
                    const content = docNode.parts[current.offset] ?? 0;
                    const fits = this.fits(
                        command(content, current.indent, true),
                        emptyCommands(),
                        width - column,
                        suffix.length > 0,
                        true,
                    );
                    if(length > 2) {
                        const both = this.concat([
                            content,
                            docNode.parts[current.offset + 1] ?? 0,
                            docNode.parts[current.offset + 2] ?? 0,
                        ]);
                        const all = this.fits(
                            command(both, current.indent, true),
                            emptyCommands(),
                            width - column,
                            suffix.length > 0,
                            true,
                        );
                        stack.push(command(current.doc, current.indent, current.flat, current.offset + 2));
                        stack.push(command(docNode.parts[current.offset + 1] ?? 0, current.indent, all));
                        stack.push(command(content, current.indent, fits));
                    }
                    else {
                        if(length === 2)
                            stack.push(command(docNode.parts[current.offset + 1] ?? 0, current.indent, fits));
                        stack.push(command(content, current.indent, fits));
                    }
                }
            }
            else if(docNode.kind === 'if')
                stack.push(command(docNode.parts[current.flat ? 1 : 0] ?? 0, current.indent, current.flat));
            else if(docNode.kind === 'suffix')
                suffix.push(command(docNode.parts[0] ?? 0, current.indent, current.flat));
            else if(docNode.kind === 'boundary') {
                if(suffix.length > 0) stack.push(command(this.add('hard'), current.indent, current.flat));
            }
            else if(
                docNode.kind === 'line' ||
                docNode.kind === 'soft' ||
                docNode.kind === 'hard' ||
                docNode.kind === 'literal'
            ) {
                if(current.flat && (docNode.kind === 'line' || docNode.kind === 'soft')) {
                    if(docNode.kind === 'line') {
                        result += ' ';
                        column++;
                    }
                }
                else {
                    if(current.flat) remeasure = true;
                    if(suffix.length > 0) {
                        stack.push(current);
                        for(let index = suffix.length - 1; index >= 0; index--)
                            stack.push(suffix[index] ?? panic('suffix'));
                        suffix.splice(0);
                    }
                    else if(docNode.kind === 'literal') {
                        result += '\n';
                        column = 0;
                    }
                    else {
                        let end = result.length;
                        while(end > 0 && (result.charCodeAt(end - 1) === 32 || result.charCodeAt(end - 1) === 9)) end--;
                        // Concatenate directly after trimming: appending to a shared slice currently
                        // underflows the runtime's capacity check (gaps/7_shared_slice_append.ts).
                        const newline = `\n${repeatText(tabs ? '\t' : ' ', current.indent * (tabs ? 1 : tabWidth))}`;
                        if(end !== result.length) result = result.slice(0, end) + newline;
                        else result += newline;
                        column = current.indent * tabWidth;
                    }
                }
            }
            else if(docNode.kind !== 'break') {
                for(let index = docNode.parts.length - 1; index >= 0; index--)
                    stack.push(command(docNode.parts[index] ?? 0, current.indent, current.flat));
            }
            if(stack.length === 0 && suffix.length > 0) {
                for(let index = suffix.length - 1; index >= 0; index--) stack.push(suffix[index] ?? panic('suffix'));
                suffix.splice(0);
            }
        }
        return result;
    }
}
