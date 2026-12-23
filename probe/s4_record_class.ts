class Maker<T extends object> {
    none(): { readonly v: Partial<T> } {
        return { v: {} };
    }
}
const got: { readonly v: Partial<Record<string, string>> } = new Maker<Record<string, string>>().none();
const key = ['a', 'b'].join('');
console.log(got.v[key] ?? 'none');
