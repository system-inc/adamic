function* make<T extends { readonly v: string | number }>(from: T): Generator<T['v'], void, unknown> {
    yield 4660;
}
for(const text of make<{ readonly v: string }>({ v: 'hello' })) console.log(text.slice(1));
