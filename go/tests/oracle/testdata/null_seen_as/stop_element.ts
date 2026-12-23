function say(from: readonly (readonly number[] | string | null)[]): string {
    return from.map((one) => (one === null ? 'null' : 'there')).join();
}
const held: readonly (readonly number[] | null)[] = [null];
console.log(say(held));
