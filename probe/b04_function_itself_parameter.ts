function hand<T extends (value: number) => string>(to: T): string {
    return to(4660);
}
const held: (value: string | number) => string = (value: string | number) => String(value);
console.log(hand<(value: string | number) => string>(held));
