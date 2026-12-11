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
function probe(r: Fields, undefined: number): void {
    console.log(String(r.exports === undefined));
}
probe({}, 0);
