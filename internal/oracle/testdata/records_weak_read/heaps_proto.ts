interface Table {
    [key: string]: number | string;
    total: number;
}
const table: Table = { total: 2 };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
interface Fields {
    readonly __proto__?: number;
}
function weak(e: Fields): void {
    console.log(String(e.__proto__));
}
weak({});
