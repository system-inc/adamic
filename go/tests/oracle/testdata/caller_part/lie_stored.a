interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => T['v'];
}
class Holder {
    kept: Maker<string | number>['make'] = () => 4660;
}
console.log(new Holder().kept<{ readonly v: string }>({ v: 'hello' }).slice(1));
