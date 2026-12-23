function part<T extends object>(from: T): Partial<T> {
    return from;
}
const held: { v: string } = { v: 'hello' };
const seen: { v?: string } = part<{ v: string }>(held);
delete seen.v;
console.log(held.v.slice(1));
