function same<T extends { readonly v: string }>(from: T): { [P in keyof T]: T[P] } {
    return from;
}
console.log(same<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
