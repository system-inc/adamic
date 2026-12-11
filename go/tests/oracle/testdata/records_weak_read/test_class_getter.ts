// Language's t06 on #x71hrrs: a class whose getter answers the weak field reaches Fields by plain assignability,
// beside a record. The record branch can hold its object member by tag, and the class instance is
// read by name (#gshbgts). Node prints the two keys, truthy, 1 and falsy.
type Value = object | string | number | boolean;
interface Table {
    [key: string]: number | string | boolean | undefined;
    exports: string;
}
interface Fields {
    readonly exports?: Value;
}
const table: Table = { exports: '' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
class Lazy {
    reads = 0;
    get exports(): Value {
        this.reads = this.reads + 1;
        return 'lazy';
    }
}
function probe(r: Fields): void {
    console.log(r.exports ? 'truthy' : 'falsy');
}
const lazy = new Lazy();
probe(lazy);
console.log(String(lazy.reads));
probe(table);
