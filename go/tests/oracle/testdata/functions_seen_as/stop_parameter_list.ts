function first(list: readonly (string | number)[]): string {
    return String(list[0]);
}
function hand(take: (list: readonly number[]) => string): string {
    return take([1]);
}
console.log(hand(first));
