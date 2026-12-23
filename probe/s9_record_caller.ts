function make<T extends object>(from: T): T {
    return { ...from, extra: 4660 };
}
const made = make<Readonly<Record<string, string>>>({ v: 'hello' });
const extra = made['extra'];
console.log(extra === undefined ? 'none' : extra.slice(1));
