function hand(to: { readonly take: (value: number) => string }): string {
    return to.take(4660);
}
const held: { readonly take: (value: string | number) => string } = { take: (value: string | number) => String(value) };
console.log(hand(held));
