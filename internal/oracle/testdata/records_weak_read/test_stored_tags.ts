type Value = string | number | null | object;
interface Table {
    [key: string]: Value;
    exports: string;
}
interface Fields {
    readonly exports?: Value;
}
function stored(value: Value): Value {
    return value;
}
function probe(r: Fields): void {
    if(r.exports) console.log('truthy');
    else console.log('falsy');
}
const table: Table = { exports: '' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
table['ex' + 'ports'] = stored(7);
probe(table);
table['ex' + 'ports'] = stored('');
probe(table);
table['ex' + 'ports'] = stored(0);
probe(table);
table['ex' + 'ports'] = stored(null);
probe(table);
table['ex' + 'ports'] = stored([1, 2]);
probe(table);
probe({});
