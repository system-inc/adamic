type Part<T extends { readonly v: string | number }> = [T] extends [{ readonly w: string }] ? T['v'] : T['v'];
function make<T extends { readonly v: string | number }>(from: T, take: (part: Part<T>) => void): void {
    take(4660);
}
make<{ readonly v: string }>({ v: 'hello' }, (part) => {
    console.log(part.slice(1));
});
