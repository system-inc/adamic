function say(one: readonly number[] | null): string {
    return one === null ? 'null' : 'there';
}
function field(from: { readonly v: readonly number[] | null | undefined }): readonly number[] | null {
    return from.v === undefined ? null : from.v;
}
function variable(from: { readonly v: readonly number[] | null | undefined }): readonly number[] | null {
    const one = from.v;
    if (one === undefined) return null;
    return one;
}
console.log(say(field({ v: null })) + say(field({ v: [1] })) + say(variable({ v: null })) + say(variable({ v: [1] })));
