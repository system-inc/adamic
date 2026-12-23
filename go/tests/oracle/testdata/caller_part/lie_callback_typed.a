interface Each<K extends string | number> {
    readonly each: <T extends { readonly v: K }>(from: T, use: (x: T['v']) => void) => void;
}
const either: Each<string | number> = {
    each: (from: { readonly v: string | number }, use: (x: number) => void): void => {
        use(4660);
    },
};
either.each<{ readonly v: string }>({ v: 'hello' }, (x) => {
    console.log(x.slice(1));
});
