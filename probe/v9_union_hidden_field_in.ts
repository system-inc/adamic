interface A { readonly kind: 'a'; readonly f: number; readonly g: string }
interface B { readonly kind: 'b' }
function make<T extends { readonly kind: string }>(from: T): T {
    return { ...from, f: 4660 };
}
const start: A | B = [{ kind: 'b' as const }][0]!;
const made = make<A | B>(start);
if('f' in made) console.log(made.g.slice(1));
else console.log('no f');
