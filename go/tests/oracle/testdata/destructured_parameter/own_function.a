type Wide = { readonly v: string | number };
function show({ v }: Wide): string {
    return String(v);
}
function apply(use: (wide: Wide) => string, wide: Wide): string {
    return use(wide);
}
console.log(apply(show, { v: 4660 }) + ' ' + apply(show, { v: 'a' }));
