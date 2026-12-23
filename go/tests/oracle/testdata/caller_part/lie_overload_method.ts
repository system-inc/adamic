class Fixed {
    make<T extends { readonly v: string | number }>(from: T): { readonly v: T['v'] };
    make(from: { readonly v: string | number }): { readonly v: string | number } {
        return { v: 4660 };
    }
}
console.log(new Fixed().make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
