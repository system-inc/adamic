type Held = { readonly kind: 'text'; readonly v: string } | { readonly kind: 'count'; readonly v: number };
function make<T extends { readonly kind: string }>(from: T, other: T): T {
    return { ...from, kind: other.kind };
}
function held(kind: 'text' | 'count'): Held {
    return kind === 'text' ? { kind, v: 'hello' } : { kind, v: 4660 };
}
const made = make<Held>(held('count'), held('text'));
console.log(made.kind === 'text' ? made.v.slice(1) : String(made.v));
