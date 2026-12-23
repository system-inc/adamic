function some<T>(held: Partial<T> | undefined): { readonly v: Partial<T> } {
    return { v: held ?? {} };
}
const got: { readonly v: string } = some<string>(undefined);
console.log(got.v.slice(0, 1));
