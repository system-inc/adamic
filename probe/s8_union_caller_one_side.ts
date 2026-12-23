interface A { readonly kind: 'a'; readonly f: string }
interface B { readonly kind: 'b' }
function make<T extends { readonly kind: string }>(from: T): T {
    return { ...from, f: 4660 };
}
const start: A | B = [{ kind: 'a' as const, f: 'hello' }][0]!;
const made = make<A | B>(start);
if(made.kind === 'a') console.log(made.f.slice(1));
