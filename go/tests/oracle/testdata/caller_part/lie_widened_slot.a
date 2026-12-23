interface Source<K extends string | number> {
    readonly read: <T extends { readonly v: K }>() => { readonly v: T['v'] };
}
const numbers: Source<number> = { read: () => ({ v: 4660 }) };
const either: Source<string | number> = numbers;
console.log(either.read<{ readonly v: string }>().v.slice(1));
