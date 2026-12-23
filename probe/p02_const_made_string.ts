function none<T>(): { readonly v: Partial<T> } {
    const made = {};
    return { v: made };
}
const got: { readonly v: string } = none<string>();
console.log(got.v.slice(0, 1));
