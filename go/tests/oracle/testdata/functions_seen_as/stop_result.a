function make(): { readonly v: number } {
    return { v: 1 };
}
function read(from: () => { readonly v: string | number }): string {
    return String(from().v);
}
console.log(read(make));
