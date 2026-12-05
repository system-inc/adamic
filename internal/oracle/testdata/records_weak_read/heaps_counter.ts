interface Table {
    [key: string]: number | string | boolean | undefined;
    f: string;
}
interface Fields {
    readonly f?: string | number | boolean;
}
class Counter {
    reads = 0;
    get f(): string | number | boolean {
        this.reads = this.reads + 1;
        return this.reads;
    }
}
function weak(e: Fields): void {
    console.log(String(e.f));
}
const table: Table = { f: 'record' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
const c = new Counter();
weak(c);
weak(c);
weak(table);
