function say(one: readonly number[] | null): string {
    return one === null ? 'null' : 'there';
}
function back(from: { readonly v: readonly number[] | string | null }): readonly number[] | null {
    return typeof from.v === 'string' ? null : from.v;
}
console.log(say(back({ v: null })) + say(back({ v: [1] })));
