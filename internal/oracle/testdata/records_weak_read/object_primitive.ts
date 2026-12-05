type Entry = string | number | object;
interface Table {
    [key: string]: Entry;
    exports: string;
}
interface Fields {
    readonly exports?: string | object;
}
function keep(value: string | object | undefined): void {
    console.log(typeof value);
}
function probe(r: Fields): void {
    keep(r.exports);
}
const table: Table = { exports: '' };
Object.keys(table);
table['ex' + 'ports'] = 42;
probe(table);
