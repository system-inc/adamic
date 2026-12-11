type Value = string | number | boolean;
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
class Derived extends Lazy {}
const lazy = new Derived();
probe(lazy);
console.log(String(lazy.reads));
probe(table);
