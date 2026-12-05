interface Table {
    [key: string]: number | string;
    total: number;
    f: number;
}
interface Fields {
    readonly f?: number;
}

let calls = 0;
const holder = {
    get f(): number {
        calls = calls + 1;
        return 40 + calls;
    },
};
const copy = { ...holder };
console.log('at spread: ' + String(calls));

function weak(e: Fields): void {
    console.log(String(e.f));
}
const table: Table = { total: 2, f: 7 };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
weak(copy);
weak(table);
console.log(String(calls));
