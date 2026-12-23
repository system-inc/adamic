function none<T extends { readonly v: string | object }>(): { readonly w: Partial<T['v']> } {
    return { w: {} };
}
const got: { readonly w: string } = none<{ readonly v: string }>();
console.log(got.w.slice(0, 1));
