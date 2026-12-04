// The composed tree has heterogeneous properties. Each kind has its own table;
// object links remain integer handles, with one strong arena owner.
import { panic } from 'adamic';
import { quote } from '../selector/nodes.ts';
import { ObjectNode } from './object_node.ts';

export class Tree {
    readonly nodes: ObjectNode[] = [];
    root = 0;
    at(index: number): ObjectNode {
        return this.nodes[index] ?? panic('missing composed CSS node');
    }
    make(type = '', ast = false): number {
        const result = this.nodes.length;
        const node = new ObjectNode();
        node.ast = ast || type !== '';
        if(type !== '') {
            node.setString('type', type);
        }
        this.nodes.push(node);
        return result;
    }
    literal(value: string): number {
        const result = this.make();
        const node = this.at(result);
        node.literal = true;
        node.literalValue = value;
        return result;
    }
    ensure(index: number, key: string): number {
        const node = this.at(index);
        let child = node.object(key);
        if(child < 0) {
            child = this.make();
            node.setObject(key, child);
        }
        return child;
    }
    // Missing objects read like empty objects, without materializing properties.
    maybe(index: number): ObjectNode {
        return index < 0 ? new ObjectNode() : this.at(index);
    }
    children(index: number, key: string): number[] {
        const node = this.at(index);
        const result: number[] = [];
        const object = node.object(key);
        if(object >= 0 && !this.at(object).literal && this.at(object).ast) {
            result.push(object);
        }
        for(const item of node.list(key)) {
            if(!this.at(item).literal && this.at(item).ast) {
                result.push(item);
            }
        }
        return result;
    }
}
export function renderTree(tree: Tree, index: number): string {
    const node = tree.at(index);
    if(node.literal) {
        return quote(node.literalValue);
    }
    const keys = node.keys.slice();
    keys.sort((left, right) => (left < right ? -1 : left > right ? 1 : 0));
    const parts: string[] = [];
    for(const key of keys) {
        let value = 'null';
        if(node.strings.has(key)) {
            value = quote(node.string(key));
        }
        else if(node.numbers.has(key)) {
            const number = node.numbers.get(key) ?? 0;
            value = Number.isNaN(number) ? 'null' : `${number}`;
        }
        else if(node.booleans.has(key)) {
            value = node.booleans.get(key) ? 'true' : 'false';
        }
        else if(node.objects.has(key)) {
            value = renderTree(tree, node.object(key));
        }
        else if(node.lists.has(key)) {
            const elements: string[] = [];
            for(const child of node.list(key)) {
                elements.push(renderTree(tree, child));
            }
            value = `[${elements.join(',')}]`;
        }
        parts.push(`${quote(key)}:${value}`);
    }
    const sourceIndex = node.object('source');
    if(node.ast && sourceIndex >= 0) {
        const source = tree.at(sourceIndex);
        if(node.range[0] !== source.number('startOffset') || node.range[1] !== source.number('endOffset')) {
            parts.splice(
                0,
                0,
                `${quote('<range>')}:${quote(`Range [${node.range[0]} ${node.range[1]}] disagrees with the source offsets`)}`,
            );
        }
    }
    return `{${parts.join(',')}}`;
}
