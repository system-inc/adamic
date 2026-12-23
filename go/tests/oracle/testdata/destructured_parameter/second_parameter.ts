type Wide = { readonly v: string | number };
function join(prefix: string, { v }: Wide): string {
    return prefix + String(v);
}
function apply(use: (prefix: string, wide: Wide) => string): string {
    return use('n', { v: 4660 }) + use('s', { v: 'a' });
}
console.log(apply(join));
