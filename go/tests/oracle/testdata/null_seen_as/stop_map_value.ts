function say(from: ReadonlyMap<string, readonly number[] | string | null>): string {
    return from.get('a') === null ? 'null' : 'there';
}
const held: ReadonlyMap<string, readonly number[] | null> = new Map<string, readonly number[] | null>([['a', null]]);
console.log(say(held));
