// t06's data-field twin (Language on #x71hrrs): a class whose own field answers the weak field, beside a record.
// Node prints the two keys, truthy and falsy.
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
class Data {
    exports = 'data';
}
function probe(r: Fields): void {
    console.log(r.exports ? 'truthy' : 'falsy');
}
probe(new Data());
probe(table);
