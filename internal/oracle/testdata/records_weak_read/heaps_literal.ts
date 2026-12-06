interface Table {
    [key: string]: number | string;
    total: number;
    f: number;
}
interface Fields {
    readonly f?: number | undefined;
}
const holder = {
    reads: 0,
    get f(): number | undefined {
        this.reads = this.reads + 1;
        return this.reads;
    },
};
function weak(e: Fields): void {
    console.log(String(e.f));
}
const table: Table = { total: 2, f: 7 };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
weak(holder);
weak(holder);
weak(table);
