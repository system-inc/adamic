interface Takes {
    take(one: { readonly v: number }): string;
}
class Taker {
    take(one: { readonly v: string | number }): string {
        return String(one.v);
    }
}
function hand(to: Takes): string {
    return to.take({ v: 1 });
}
console.log(hand(new Taker()));
