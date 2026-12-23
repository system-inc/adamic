interface A { readonly kind: 'a'; readonly f: string }
interface B { readonly kind: 'b'; readonly f: number }
function make<T extends { readonly kind: 'a' | 'b'; readonly f: string | number }>(from: T, other: T): { readonly kind: T['kind']; readonly f: T['f'] } {
    return { kind: from.kind, f: other.f };
}
const first: A = { kind: 'a', f: 'hello' };
const second: A = { kind: 'a', f: 'world' };
console.log(make<A>(first, second).f.slice(1));
