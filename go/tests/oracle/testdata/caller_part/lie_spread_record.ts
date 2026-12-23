function make<T extends { readonly [key: string]: string | number }>(from: T): T {
    return { ...from, v: 4660 };
}
const made = make<{ readonly [key: string]: string }>({ v: 'hello' });
console.log((made['v'] ?? 'none').slice(1));
