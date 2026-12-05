interface Table {
    [key: string]: number | string;
    total: number;
    f: number;
}
interface Fields {
    readonly f?: number;
}
class Data {
    f = 4;
}
class Unrelated {
    f(): number {
        return 5;
    }
}
function supplied(callback: () => Fields): Fields {
    return callback();
}
function weak(e: Fields): void {
    console.log(String(e.f));
}
const table: Table = { total: 2, f: 7 };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
console.log(String(new Unrelated().f()));
weak(supplied(() => new Data()));
weak(table);
