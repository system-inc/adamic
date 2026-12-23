function read(from: () => { readonly v: string | number }): string {
    return String(from().v);
}
console.log(read(() => ({ v: 1 })));
