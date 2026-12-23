function hand<T extends { take(value: number): string }>(to: T): string {
    return to.take(4660);
}
class Taker {
    take(value: string | number): string {
        return String(value);
    }
}
console.log(hand<Taker>(new Taker()));
