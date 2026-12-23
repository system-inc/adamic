type Held = { readonly kind: 'text'; readonly v: string } | { readonly kind: 'count'; readonly v: number };
function make<T extends { readonly v: string | number }>(from: T): T {
    return { ...from, v: from.v };
}
const held: Held = { kind: 'text', v: 'hello' };
const made = make<Held>(held);
console.log(made.kind === 'text' ? made.v.slice(1) : String(made.v));
