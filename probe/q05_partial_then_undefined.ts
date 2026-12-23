function part<T extends object>(from: T): { [P in keyof T]?: T[P] | undefined } {
    return from;
}
const held: { v: string } = { v: 'hello' };
const seen: { v?: string | undefined } = part<{ v: string }>(held);
seen.v = undefined;
console.log(held.v.slice(1));
