type Value = { readonly a: number } | string | number;
interface Table {
    [key: string]: number | string;
    exports: string;
}
interface Fields {
    readonly exports?: Value;
}
const table: Table = { exports: '' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
function probe(r: Fields): void {
    const u = undefined;
    console.log(String(r.exports === u));
}
probe(table);
