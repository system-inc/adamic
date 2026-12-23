type Part<T extends { readonly v: string | number }> = [T] extends [{ readonly w: string }] ? T['v'] : T['v'];
function make<T extends { readonly v: string | number }>(from: T): readonly Part<T>[] {
    return [4660];
}
for(const part of make<{ readonly v: string }>({ v: 'hello' })) console.log(part.slice(1));
