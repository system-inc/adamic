interface Table {
    [key: string]: number | string | boolean | undefined;
    f: string;
}
interface Fields {
    readonly f?: string | number | boolean;
}
class Throws {
    get f(): string | number | boolean {
        throw new Error('getter');
    }
}
function weak(e: Fields): void {
    console.log(String(e.f));
}
const table: Table = { f: 'record' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
try {
    weak(new Throws());
}
catch(e) {
    if(e instanceof Error) console.log(e.message);
}
weak(table);
