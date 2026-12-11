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
class Data {
    f = 4;
}
function weak(e: Fields | undefined): void {
    console.log(String(e?.f));
}
weak(undefined);
weak(new Data());
weak(table);
