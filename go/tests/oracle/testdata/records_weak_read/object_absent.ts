interface Table {
    [key: string]: number | string;
    anchor: number;
}
interface Fields {
    readonly exports?: object;
}
function keep(value: object | undefined): void {
    console.log(typeof value);
}
function probe(r: Fields): void {
    keep(r.exports);
}
const table: Table = { anchor: 1 };
Object.keys(table);
table['extra'] = 2;
probe({});
