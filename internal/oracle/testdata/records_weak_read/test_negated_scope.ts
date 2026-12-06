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
function probe(r: Fields | undefined): void {
    if(!r || !r.exports) console.log('missing');
    else console.log('present');
}
probe(undefined);
probe(table);
table.exports = 'yes';
probe(table);
