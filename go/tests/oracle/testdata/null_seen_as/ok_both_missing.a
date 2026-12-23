function say(from: { readonly v: readonly number[] | null | undefined }): string {
    return from.v === null ? 'null' : from.v === undefined ? 'undefined' : 'there';
}
console.log(say({ v: null }) + say({ v: undefined }) + say({ v: [1] }));
