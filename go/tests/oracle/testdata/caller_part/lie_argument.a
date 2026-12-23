interface Maker<K extends string | number> {
    readonly make: <T extends { readonly v: K }>(from: T) => T['v'];
}
function run(make: Maker<string | number>['make']): string {
    return make<{ readonly v: string }>({ v: 'hello' });
}
console.log(run(() => 4660).slice(1));
