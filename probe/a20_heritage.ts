class Holder<T extends { readonly v: string | number }> {
    readonly from: T;
    constructor(from: T) {
        this.from = from;
    }
    text(): string {
        return String(this.from.v);
    }
}
class Count extends Holder<{ readonly v: number }> {}
console.log(new Count({ v: 4660 }).text());
