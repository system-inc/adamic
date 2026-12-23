function make<T extends { readonly v: string }>(from: T): T & { readonly extra: number } {
    return { ...from, extra: 1 };
}
const made = make<{ readonly v: string }>({ v: 'hello' });
console.log(`${made.v} ${made.extra}`);
