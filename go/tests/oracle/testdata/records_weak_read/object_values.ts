type Entry = string | { a: number } | number[] | Map<string, number> | (() => void);
interface Table {
    [key: string]: Entry;
    exports: string;
}
interface Fields {
    readonly exports?: object | string;
}
function stored(value: Entry): Entry {
    return value;
}
function kept(value: object): void {
    console.log(typeof value);
}
function probe(r: Fields): void {
    if(!r.exports || typeof r.exports === 'string') return;
    kept(r.exports);
}
function callback(): void {}
const table: Table = { exports: '' };
Object.keys(table);
table['ex' + 'ports'] = stored({ a: 1 });
probe(table);
table['ex' + 'ports'] = stored([1, 2]);
probe(table);
table['ex' + 'ports'] = stored(new Map<string, number>());
probe(table);
table['ex' + 'ports'] = stored(callback);
probe(table);
