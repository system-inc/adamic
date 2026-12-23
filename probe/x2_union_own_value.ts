interface A { readonly kind: 'a'; readonly f: string }
interface B { readonly kind: 'b'; readonly f: number }
function make<T extends { readonly f: string | number }>(from: T): T {
    return { ...from, f: from.f };
}
const start: A | B = [{ kind: 'a' as const, f: 'hello' }][0]!;
const made = make<A | B>(start);
if(made.kind === 'a') console.log(made.f.slice(1));
