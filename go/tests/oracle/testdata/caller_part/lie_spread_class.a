class Box<T extends { readonly v: string | number }> {
    constructor(readonly from: T) {}
    make(): T {
        return { ...this.from, v: 4660 };
    }
}
console.log(new Box<{ readonly v: string }>({ v: 'hello' }).make().v.slice(1));
