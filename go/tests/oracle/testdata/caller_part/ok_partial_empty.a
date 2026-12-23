function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: { readonly name?: string } } = none<{ readonly name: string }>();
console.log(String(got.v.name === undefined));
