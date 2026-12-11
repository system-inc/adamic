type Value = string | number | undefined | null | object;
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
    if(r.exports === undefined) console.log('undefined');
    if(r.exports !== null) console.log('not null');
}
const table: Table = { exports: '' };
table['extra'] = 2;
table['ex' + 'ports'] = stored(undefined);
if(Object.keys(table).length !== 2) console.log('explicit key lost');
probe(table);
probe({});
