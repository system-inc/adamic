function read<T extends () => { readonly v: string | number }>(from: T): string {
    return String(from().v);
}
function make(): { readonly v: number } {
    return { v: 1 };
}
console.log(read(make));
