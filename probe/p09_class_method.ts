class Maker<T> {
    none(): { readonly v: Partial<T> } {
        return { v: {} };
    }
}
console.log(new Maker<string>().none().v.slice(0, 1));
