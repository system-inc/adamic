function clear<T extends { v: string }>(from: T): void {
    const seen: { [P in keyof T]: T[P] | null } = from;
    seen.v = null;
}
const held: { v: string } = { v: 'hello' };
clear<{ v: string }>(held);
console.log(held.v.slice(1));
