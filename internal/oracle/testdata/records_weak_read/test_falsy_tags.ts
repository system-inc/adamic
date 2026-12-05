type Value = string | number | boolean | null | object;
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
Object.keys(table);
table['ex' + 'ports'] = stored(NaN);
probe(table);
table['ex' + 'ports'] = stored(-0);
probe(table);
table['ex' + 'ports'] = stored(false);
probe(table);
table['ex' + 'ports'] = stored(true);
probe(table);
