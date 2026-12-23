function clear<T extends object, K extends keyof T>(from: T, key: K): void {
    const seen: { [P in keyof T]: T[P] | undefined } = from;
    seen[key] = undefined;
}
const held: { v: string } = { v: 'hello' };
clear<{ v: string }, 'v'>(held, 'v');
console.log(held.v.slice(1));
