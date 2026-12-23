function hand<T extends { readonly take: (value: number) => string }>(to: T): string {
    return to.take(1);
}
const one: { readonly take: (value: string | number) => string } = {
    take: (value: string | number) => String(value),
};
console.log(hand<{ readonly take: (value: string | number) => string }>(one));
