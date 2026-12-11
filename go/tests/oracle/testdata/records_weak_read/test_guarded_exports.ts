type Value = object | string | number;
interface Table {
    [key: string]: number | string;
    exports: string;
}
interface Fields {
    readonly exports?: Value;
}
const table: Table = { exports: '' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
function probe(r: Fields, flag: boolean): void {
    if(flag && true && r.exports) console.log('present');
    else console.log('missing');
}
probe(table, true);
table.exports = 'yes';
probe(table, true);
probe(table, false);
