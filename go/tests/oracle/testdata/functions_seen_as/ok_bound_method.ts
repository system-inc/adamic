function hand<T extends { take(value: number): string }>(to: T): string {
    return to.take(1);
}
class Taker {
    take(value: string | number): string {
        return String(value);
    }
}
console.log(hand(new Taker()));
