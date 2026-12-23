function writable<T extends object>(from: T): { -readonly [P in keyof T]: T[P] } {
    return from;
}
const seen: { v: string } = writable<{ readonly v: string }>({ v: 'hello' });
seen.v = 'bye';
console.log(seen.v);
