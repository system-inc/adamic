interface Table {
    [key: string]: number | string | boolean | undefined;
    name: string;
    message: string;
}
interface Fields {
    readonly name?: string | number;
    readonly message?: string | number;
}
function weak(e: Fields): void {
    console.log(String(e.name));
    console.log(String(e.message));
}
const table: Table = { name: 'record', message: 'value' };
table['extra'] = 'extra';
for(const key of Object.keys(table)) console.log(key);
const plain: Error = new Error();
weak(plain);
plain.name = 'written';
plain.message = 'own';
weak(plain);
const derived: Error = new TypeError();
weak(derived);
derived.name = 'written';
derived.message = 'own';
weak(derived);
weak(table);
