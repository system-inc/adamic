interface Table {
    [key: string]: number | string;
    anchor: number;
}
interface Fields {
    readonly imports?: object;
}
function keep(lookupTable: object): void {
    console.log(typeof lookupTable);
}
function probe(r: Fields): void {
    if(!r.imports) return;
    keep(r.imports);
}
const table: Table = { anchor: 1 };
Object.keys(table);
table['extra'] = 2;
probe({ imports: [1] });
