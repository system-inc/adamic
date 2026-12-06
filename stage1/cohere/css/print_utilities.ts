// CSS printer predicates and path reads from cohere/utilities.go and print_helpers.go.
import type { Tree } from './tree.ts';
import type { ByteView } from './byte_view.ts';
import { Node } from './node.ts';
export class Path {
    readonly tree: Tree;
    readonly nodes: number[];
    readonly keys: string[];
    readonly positions: number[];
    constructor(tree: Tree, nodes: number[], keys: string[], positions: number[]) {
        this.tree = tree;
        this.nodes = nodes;
        this.keys = keys;
        this.positions = positions;
    }
    node(): Node {
        return this.up(0);
    }
    up(depth: number): Node {
        return new Node(this.tree, this.nodes[this.nodes.length - depth - 1] ?? -1);
    }
    key(depth = 0): string {
        return this.keys[this.keys.length - depth - 1] ?? '';
    }
    child(key: string, position = -1): Path {
        const node = this.node();
        const index = position < 0 ? node.child(key).index : (node.list(key)[position] ?? -1);
        return new Path(this.tree, [...this.nodes, index], [...this.keys, key], [...this.positions, position]);
    }
    parent(): Path {
        return new Path(this.tree, this.nodes.slice(0, -1), this.keys.slice(0, -1), this.positions.slice(0, -1));
    }
    ancestor(type: string): Node {
        for(let index = this.nodes.length - 2; index >= 0; index--) {
            const node = new Node(this.tree, this.nodes[index] ?? -1);
            if(node.type() === type) return node;
        }
        return new Node(this.tree, -1);
    }
    sibling(delta: number): Node {
        const position = this.positions[this.positions.length - 1] ?? -1;
        return new Node(this.tree, position < 0 ? -1 : (this.up(1).list(this.key())[position + delta] ?? -1));
    }
    last(): boolean {
        return (this.positions[this.positions.length - 1] ?? -1) === this.up(1).list(this.key()).length - 1;
    }
    insideRule(names: readonly string[]): boolean {
        return names.includes(this.ancestor('css-atrule').string('name').toLowerCase());
    }
    insideFunc(name: string): boolean {
        return this.ancestor('value-func').string('value').toLowerCase() === name;
    }
    icss(): boolean {
        for(let index = this.nodes.length - 2; index >= 0; index--) {
            const node = new Node(this.tree, this.nodes[index] ?? -1);
            if(
                node.type() === 'css-rule' &&
                (node.raw('selector').startsWith(':import') || node.raw('selector').startsWith(':export'))
            )
                return true;
        }
        return false;
    }
}
export function lower(value: string): string {
    return value.replace(/Σ/g, 'σ').toLowerCase();
}
export function maybeLower(value: string): string {
    return value.includes('$') ||
        value.includes('@') ||
        value.includes('#') ||
        value.startsWith('%') ||
        value.startsWith('--') ||
        value.startsWith(':--') ||
        (value.includes('(') && value.includes(')'))
        ? value
        : lower(value);
}
export function inlineLast(text: string): boolean {
    return text.slice(Math.max(text.lastIndexOf('\n'), text.lastIndexOf('\r')) + 1).includes('//');
}
export function emptyBefore(node: Node): boolean {
    return node.child('raws').data().strings.has('before') && node.raw('before') === '';
}
export function control(node: Node, scss: boolean): boolean {
    return scss && node.type() === 'css-atrule' && ['if', 'else', 'for', 'each', 'while'].includes(node.string('name'));
}
export function placeholder(node: Node): boolean {
    return node.type() === 'value-atword' && node.string('value').startsWith('prettier-placeholder-');
}
export function operator(node: Node, values = '*/+-%'): boolean {
    return node.type() === 'value-operator' && values.includes(node.string('value')) && node.string('value') !== '';
}
export function word(node: Node): boolean {
    return node.type() === 'value-word' || node.type() === 'value-atword';
}
export function valueWord(node: Node, value: string): boolean {
    return node.type() === 'value-word' && node.string('value') === value;
}
export function inlineValue(node: Node): boolean {
    return node.type() === 'value-comment' && node.truth('inline');
}
export function pair(node: Node): boolean {
    return (
        node.type() === 'value-comma_group' &&
        node.list('groups').length > 1 &&
        new Node(node.tree, node.list('groups')[1] ?? -1).type() === 'value-colon'
    );
}
export function parenPair(node: Node): boolean {
    return node.type() === 'value-paren_group' && pair(new Node(node.tree, node.list('groups')[0] ?? -1));
}
export function parens(node: Node): boolean {
    return (
        node.type() === 'value-paren_group' &&
        node.child('open').string('value') === '(' &&
        node.child('close').string('value') === ')'
    );
}
export function mapItem(path: Path, scss: boolean): boolean {
    if(!scss) return false;
    const node = path.node();
    const groups = node.list('groups');
    const parent = path.up(1);
    const grand = path.up(2);
    if(groups.length === 0) return false;
    if(
        node.type() === 'value-paren_group' &&
        node.child('open').index >= 0 &&
        node.child('close').index >= 0 &&
        groups.length === 1 &&
        new Node(node.tree, groups[0] ?? -1).type() !== 'value-comma_group'
    )
        return false;
    if(parent.type() === 'value-func' && parent.string('value') === 'if') return false;
    if(!parenPair(node) && !parenPair(grand)) return false;
    if(path.ancestor('css-decl').string('prop').startsWith('$')) return true;
    if(parenPair(grand)) return !parent.list('groups').some((group) => operator(new Node(node.tree, group)));
    return grand.type() === 'value-func';
}
export function breakList(path: Path): boolean {
    const node = path.node();
    return (
        node.type() === 'value-paren_group' &&
        node.child('open').index < 0 &&
        node.list('groups').some((group) => new Node(node.tree, group).type() === 'value-comma_group') &&
        path.up(1).type() === 'value-value' &&
        path.key() === 'group' &&
        path.up(2).type() === 'value-root' &&
        path.key(1) === 'group' &&
        path.key(2) === 'value' &&
        ((path.up(3).type() === 'css-decl' && !path.up(3).string('prop').startsWith('--')) ||
            (path.up(3).type() === 'css-atrule' && path.up(3).truth('variable')))
    );
}
export function precedeSoft(path: Path): boolean {
    return (
        path.node().type() === 'value-paren_group' &&
        path.node().child('open').index < 0 &&
        path.up(1).type() === 'value-value' &&
        path.up(2).type() === 'value-root' &&
        path.up(3).type() === 'css-decl' &&
        path.key() === 'group' &&
        path.key(1) === 'group' &&
        path.key(2) === 'value'
    );
}
function hasNewlineAt(text: string, start: number, backwards: boolean): boolean {
    let index = backwards ? start - 1 : start;
    while(index >= 0 && index < text.length && (text[index] === ' ' || text[index] === '\t'))
        index += backwards ? -1 : 1;
    return /[\n\r\u2028\u2029]/.test(text.slice(index, index + 1));
}
export function hasNewline(view: ByteView, offset: number, backwards: boolean): boolean {
    return hasNewlineAt(view.text, view.prefixLength(offset), backwards);
}
export function nextEmpty(view: ByteView, offset: number): boolean {
    let index = view.prefixLength(offset);
    let old = -1;
    while(old !== index) {
        old = index;
        while(index < view.text.length && ',; \t'.includes(view.text[index] ?? '')) index++;
        if(view.text.slice(index, index + 2) === '/*') {
            const end = view.text.indexOf('*/', index + 2);
            if(end >= 0) index = end + 2;
        }
        while(index < view.text.length && ' \t'.includes(view.text[index] ?? '')) index++;
    }
    if(view.text.slice(index, index + 2) === '//') {
        while(index < view.text.length && view.text[index] !== '\n' && view.text[index] !== '\r') index++;
    }
    if(view.text.slice(index, index + 2) === '\r\n') index += 2;
    else if(/[\n\r\u2028\u2029]/.test(view.text.slice(index, index + 1))) index++;
    else return false;
    return hasNewlineAt(view.text, index, false);
}
