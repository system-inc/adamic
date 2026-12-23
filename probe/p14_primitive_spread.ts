function copy<T>(from: T): { readonly v: Partial<T> } {
    return { v: { ...from } };
}
const got: { readonly v: string } = copy<string>('hello');
console.log(got.v.slice(1));
