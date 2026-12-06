interface Table {
    [key: string]: number | string;
    total: number;
    f: number;
}
interface Fields {
    readonly f?: number;
}
const table: Table = { total: 2, f: 7 };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
interface Data {
    f?: number;
}
class Data {}
function weak(e: Fields): void {
    console.log(String(e.f));
}
weak(new Data());
weak(table);
