// One node of the composed tree: its properties, a table for each kind. tree.ts says how the tree owns them.
import { List } from './list.ts';

export class ObjectNode {
    readonly keys: string[] = [];
    readonly strings = new Map<string, string>();
    readonly numbers = new Map<string, number>();
    readonly booleans = new Map<string, boolean>();
    readonly objects = new Map<string, number>();
    readonly lists = new Map<string, List>();
    readonly nulls = new Set<string>();
    readonly range: number[] = [0, 0];
    ast = false;
    literal = false;
    literalValue = '';
    mark(key: string): void {
        if(!this.keys.includes(key)) {
            this.keys.push(key);
        }
    }
    clear(key: string): void {
        this.strings.delete(key);
        this.numbers.delete(key);
        this.booleans.delete(key);
        this.objects.delete(key);
        this.lists.delete(key);
        this.nulls.delete(key);
    }
    remove(key: string): void {
        this.clear(key);
        const index = this.keys.indexOf(key);
        if(index >= 0) {
            this.keys.splice(index, 1);
        }
    }
    setString(key: string, value: string): void {
        this.clear(key);
        this.strings.set(key, value);
        this.mark(key);
    }
    setNumber(key: string, value: number): void {
        this.clear(key);
        this.numbers.set(key, value);
        this.mark(key);
    }
    setBoolean(key: string, value: boolean): void {
        this.clear(key);
        this.booleans.set(key, value);
        this.mark(key);
    }
    setObject(key: string, value: number): void {
        this.clear(key);
        if(value < 0) {
            this.nulls.add(key);
        }
        else {
            this.objects.set(key, value);
        }
        this.mark(key);
    }
    setList(key: string, value: number[]): void {
        this.clear(key);
        this.lists.set(key, new List(value));
        this.mark(key);
    }
    string(key: string): string {
        return this.strings.get(key) ?? '';
    }
    number(key: string): number {
        const value = this.numbers.get(key) ?? 0;
        return Number.isNaN(value) ? 0 : value;
    }
    object(key: string): number {
        return this.objects.get(key) ?? -1;
    }
    list(key: string): number[] {
        const value = this.lists.get(key);
        return value === undefined ? [] : value.items;
    }
    type(): string {
        return this.string('type');
    }
}
