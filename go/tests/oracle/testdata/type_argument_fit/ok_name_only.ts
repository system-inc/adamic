class Held<U> {
    readonly value: U;
    constructor(value: U) {
        this.value = value;
    }
}
class Named<T extends { readonly v: string | number }> extends Held<T['v']> {}
function make<T extends { readonly v: string | number }>(value: T['v']): Named<T> {
    return new Named<T>(value);
}
console.log(String(make<{ readonly v: number }>(1).value + 1));
console.log(make<{ readonly v: string }>('hello').value.slice(1));
