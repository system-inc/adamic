interface A { readonly kind: 'a'; readonly f: string }
interface B { readonly kind: 'b'; readonly f: number }
function make<T extends { readonly kind: 'a' | 'b' }>(from: T, other: T): T {
    return { ...from, kind: other.kind };
}
const first: A | B = [{ kind: 'b' as const, f: 4660 }][0]!;
const second: A | B = [{ kind: 'a' as const, f: 'hello' }][0]!;
const made = make<A | B>(first, second);
if(made.kind === 'a') console.log(made.f.slice(1));
