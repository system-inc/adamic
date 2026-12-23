interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => T['v'];
}
function give(): Maker<string | number>['make'] {
    return () => 4660;
}
console.log(give()<{ readonly v: string }>({ v: 'hello' }).slice(1));
