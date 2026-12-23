function read<T extends Iterable<string | number>>(from: T): string {
    let text = '';
    for (const one of from) text += String(one);
    return text;
}
const held: ReadonlySet<number> = new Set<number>([4660, 2]);
console.log(read<ReadonlySet<number>>(held));
