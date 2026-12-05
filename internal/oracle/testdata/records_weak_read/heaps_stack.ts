interface Table {
    [key: string]: number | string | boolean | undefined;
    stack: string;
}
interface Fields {
    readonly stack?: string | number;
}
function weak(e: Fields): void {
    console.log(e.stack ? 'present' : 'absent');
}
const table: Table = { stack: 'record' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
weak(new Error());
weak(table);
