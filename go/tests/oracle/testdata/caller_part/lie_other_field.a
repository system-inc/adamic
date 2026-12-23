function make<T extends { readonly v: string | number; readonly w: string | number }>(from: T): { readonly v: T['v'] } {
    return { v: from.w };
}
console.log(make<{ readonly v: string; readonly w: number }>({ v: 'hello', w: 4660 }).v.slice(1));
