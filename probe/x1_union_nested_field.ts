interface A { readonly kind: 'a'; readonly inner: { readonly f: string } }
interface B { readonly kind: 'b'; readonly inner: { readonly f: number } }
function make<T extends { readonly inner: { readonly f: string | number } }>(from: T): T {
    return { ...from, inner: { f: 4660 } };
}
const start: A | B = [{ kind: 'a' as const, inner: { f: 'hello' } }][0]!;
const made = make<A | B>(start);
if(made.kind === 'a') console.log(made.inner.f.slice(1));
