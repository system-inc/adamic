type Entry = string | null | object;
interface Table {
    [key: string]: Entry;
    exports: string;
}
interface Fields {
    readonly exports?: string | object;
}
function stored(value: Entry): Entry {
    return value;
}
function keep(value: string | object | undefined): void {
    console.log(typeof value);
}
function probe(r: Fields): void {
    keep(r.exports);
}
const table: Table = { exports: '' };
Object.keys(table);
table['ex' + 'ports'] = stored(null);
probe(table);
