function* make(): Generator<number, void, undefined> {
    yield 4660;
}
function read<T extends Iterable<string | number>>(from: T): string {
    let text = '';
    for (const one of from) text += String(one);
    return text;
}
console.log(read<Generator<number, void, undefined>>(make()));
