type Entry = string | { readonly a: number };
interface Table {
    [key: string]: Entry;
    exports: string;
}
interface Fields {
    readonly exports?: Entry;
}
function probe(r: Fields): void {
    const value = r.exports;
    console.log(typeof value);
}
const table: Table = { exports: '' };
Object.keys(table);
table['ex' + 'ports'] = 'value';
probe(table);
