function part<T extends object>(from: T): { [P in keyof T]?: T[P] } {
    return from;
}
const held: { v: string } = { v: 'hello' };
const seen: { v?: string } = part<{ v: string }>(held);
seen.v = 'bye';
console.log(held.v.slice(1));
