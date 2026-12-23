interface A { readonly kind: 'a'; readonly f: string }
interface B { readonly kind: 'b'; readonly f: number }
function make<T extends { readonly f: string | number }>(from: T, other: T): T {
    return { ...from, f: other.f };
}
const first: A | B = [{ kind: 'a' as const, f: 'hello' }][0]!;
const second: A | B = [{ kind: 'b' as const, f: 4660 }][0]!;
const made = make<A | B>(first, second);
if(made.kind === 'a') console.log(made.f.slice(1));
