class Held<T extends { readonly v: string | number }> {
    readonly from: T;
    constructor(from: T) {
        this.from = from;
    }
    take(): T['v'] {
        return this.from.v;
    }
}
console.log(new Held<{ readonly v: string }>({ v: 'hello' }).take().slice(1));
