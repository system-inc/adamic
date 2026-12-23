function show(one: { readonly v: string | number }): string {
    return String(one.v);
}
function apply<T>(value: T, take: (value: T) => string): string {
    return take(value);
}
const one: { readonly v: number } = { v: 1 };
console.log(apply(one, show));
