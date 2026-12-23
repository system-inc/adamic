function hand<T extends { readonly take: (value: number) => string }>(to: T): string {
    return to.take(4660);
}
const held: { readonly take: (value: string | number) => string } = { take: (value: string | number) => String(value) };
console.log(hand<{ readonly take: (value: string | number) => string }>(held));
