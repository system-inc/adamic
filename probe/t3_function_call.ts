function make<T extends { readonly v: string | number }>(from: T, use: (part: T['v']) => void): void {
    use.call(undefined, 4660);
}
make<{ readonly v: string }>({ v: 'hello' }, (part) => {
    console.log(part.slice(1));
});
