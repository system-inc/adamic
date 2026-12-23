function read(from: () => { readonly v: string | number }): string {
    return String(from().v);
}
console.log(read(() => ({ v: 1 })));
const made: readonly { readonly v: string | number }[] = [1, 2].map((each) => ({ v: each }));
console.log(made.map((one) => String(one.v)).join());
