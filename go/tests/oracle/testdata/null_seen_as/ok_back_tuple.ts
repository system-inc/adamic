function say(one: readonly number[] | null): string {
    return one === null ? 'null' : 'there';
}
function back(from: readonly [readonly number[] | string | null, number]): readonly number[] | null {
    return typeof from[0] === 'string' ? null : from[0];
}
console.log(say(back([null, 1])) + say(back([[1], 1])));
