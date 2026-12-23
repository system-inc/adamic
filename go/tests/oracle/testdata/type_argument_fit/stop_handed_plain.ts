function show(one: { readonly v: string | number }): string {
    return String(one.v);
}
function read<U extends string | number>(from: { readonly v: U }): string {
    return show(from);
}
console.log(read<number>({ v: 1 }));
