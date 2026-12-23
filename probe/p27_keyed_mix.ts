type Kind = { kind: 's'; v: string } | { kind: 'n'; v: number };
function mix<T extends object, K extends keyof T>(first: T, second: T, key: K): void {
    const seen: { [P in keyof T]: T[P] } = first;
    seen[key] = second[key];
}
const text: Kind = { kind: 's', v: 'hello' } as Kind;
const count: Kind = { kind: 'n', v: 4660 } as Kind;
mix<Kind, 'v'>(text, count, 'v');
if (text.kind === 's') console.log(text.v.slice(1));
