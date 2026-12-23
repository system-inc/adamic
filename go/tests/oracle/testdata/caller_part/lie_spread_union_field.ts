type Held = { readonly kind: 'text'; readonly v: string } | { readonly kind: 'list'; readonly v: readonly string[] };
function make<T extends { readonly v: string | readonly string[] }>(from: T): T {
    return { ...from, v: ['made'] };
}
const held: Held = { kind: 'text', v: 'hello' };
const made = make<Held>(held);
console.log(made.kind === 'text' ? made.v.slice(1) : String(made.v.length));
