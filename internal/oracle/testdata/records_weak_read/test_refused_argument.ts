interface Table {
    [key: string]: number | string;
    anchor: number;
}
const table: Table = { anchor: 1 };
table['record'] = 2;
for(const key of Object.keys(table)) console.log(key);
interface Fields {
    readonly exports?: { readonly a: number } | string | number;
}
function keep(value: { readonly a: number } | string | number | undefined): void {
    console.log(typeof value);
}
function probe(r: Fields): void {
    keep(r.exports);
}
probe({});
