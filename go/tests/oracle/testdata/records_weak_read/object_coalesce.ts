interface Table {
    [key: string]: number | string;
    anchor: number;
}
const table: Table = { anchor: 1 };
table['record'] = 2;
for(const key of Object.keys(table)) console.log(key);
interface Fields {
    readonly exports?: object | string | number;
}
function probe(r: Fields): void {
    const e = r.exports ?? 1;
    console.log(String(e));
}
probe({});
