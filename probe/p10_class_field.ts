class Holder<T> {
    readonly v: Partial<T> = {};
}
console.log(new Holder<string>().v.slice(0, 1));
