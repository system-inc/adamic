function nullable<T extends object>(from: T): { [P in keyof T]: T[P] | null } {
    return from;
}
const held: { v: string } = { v: 'hello' };
const seen: { v: string | null } = nullable<{ v: string }>(held);
seen.v = null;
console.log(held.v.slice(1));
