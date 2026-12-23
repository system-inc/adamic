const one: { readonly make: () => { readonly v: number } } = { make: () => ({ v: 1 }) };
function read(from: { readonly make: () => { readonly v: string | number } }): string {
    return String(from.make().v);
}
console.log(read(one));
