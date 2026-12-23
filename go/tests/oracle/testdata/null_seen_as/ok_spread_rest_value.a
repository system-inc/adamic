type Wide = readonly number[] | (() => string) | { readonly a: number } | string | null | undefined;
function say(one: Wide): string {
    return one === null ? 'null' : one === undefined ? 'undefined' : 'there';
}
const lists: (readonly number[] | null)[] = [null, [1]];
const functions: ((() => string) | null)[] = [null, (): string => 'a'];
const objects: ({ readonly a: number } | null)[] = [null, { a: 1 }];
const all = (...every: readonly Wide[]): string => every.map(say).join();
const held: { readonly all: (...every: readonly Wide[]) => string } = { all };
console.log(held.all(...lists) + held.all(...functions) + held.all(...objects));
