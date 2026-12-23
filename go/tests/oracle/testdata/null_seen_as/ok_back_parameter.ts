function say(one: readonly number[] | null): string {
    return one === null ? 'null' : 'there';
}
function back(one: readonly number[] | string | null): readonly number[] | null {
    return typeof one === 'string' ? null : one;
}
console.log(say(back(null)) + say(back([1])));
