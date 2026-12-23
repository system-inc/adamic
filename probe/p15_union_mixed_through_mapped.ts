type Kind = { kind: 's'; v: string } | { kind: 'n'; v: number };
function mix<T extends Kind>(first: T, second: T): void {
    const seen: { [P in keyof T]: T[P] } = first;
    seen.v = second.v;
}
const text: Kind = { kind: 's', v: 'hello' } as Kind;
const count: Kind = { kind: 'n', v: 4660 } as Kind;
mix<Kind>(text, count);
if (text.kind === 's') console.log(text.v.slice(1));
