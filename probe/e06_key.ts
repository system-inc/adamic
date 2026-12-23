type Wide = Readonly<Record<'a' | 'b', string | number>>;
function pick<T extends Wide, K extends 'a' | 'b'>(from: T, key: K): T[K] { return from[key]; }
const s: string = pick({ a: 'x'.repeat(2), b: 1 }, 'a'); const n: number = pick({ a: 'x', b: 9 }, 'b'); console.log(s + String(n));
