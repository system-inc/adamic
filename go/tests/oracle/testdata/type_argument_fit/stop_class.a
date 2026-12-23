class Held<T extends { readonly v: string | number }> {
    readonly from: T;
    constructor(from: T) {
        this.from = from;
    }
    read(): string {
        return String(this.from.v);
    }
}
console.log(new Held<{ readonly v: number }>({ v: 1 }).read());
