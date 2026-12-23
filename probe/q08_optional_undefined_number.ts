function loose<T extends object>(from: T): { [P in keyof T]: T[P] | undefined } {
    return from;
}
const held: { v: number } = { v: 4660 };
const seen: { v: number | undefined } = loose<{ v: number }>(held);
seen.v = undefined;
console.log(held.v.toFixed(1));
