interface Takes {
    take(value: number): string;
}
class Taker {
    take(value: string | number): string {
        return String(value);
    }
}
function hand(to: Takes): string {
    return to.take(4660);
}
console.log(hand(new Taker()));
