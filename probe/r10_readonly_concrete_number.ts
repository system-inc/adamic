function loose(from: { readonly v: number }): { readonly v: number | undefined } {
    return from;
}
console.log(String(loose({ v: 4660 }).v ?? 7));
