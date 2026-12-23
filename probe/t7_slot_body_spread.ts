interface Maker { make<T extends { readonly v: string | number }>(from: T): T }
const maker: Maker = {
    make<U extends { readonly v: string | number }>(from: U): U {
        return { ...from, ...{ v: 4660 } };
    },
};
console.log(maker.make<{ readonly v: string }>({ v: 'hello' }).v.slice(1));
