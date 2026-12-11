class C {
    field = 7;
}
type Entry = string | C;
interface Table {
    [key: string]: Entry;
    imports: string;
}
interface Fields {
    readonly imports?: object | string;
}
function stored(value: Entry): Entry {
    return value;
}
function keep(value: object): void {
    console.log(typeof value);
    const field: unknown = Reflect.get(Object(value), 'field', value);
    if(typeof field === 'number') console.log(String(field));
}
function probe(r: Fields): void {
    if(!r.imports || typeof r.imports === 'string') return;
    keep(r.imports);
}
const table: Table = { imports: '' };
Object.keys(table);
table['im' + 'ports'] = stored(new C());
probe(table);
