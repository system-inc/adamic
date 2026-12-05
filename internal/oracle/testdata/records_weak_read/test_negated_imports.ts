type Value = object | string | number;
interface Table {
    [key: string]: number | string;
    imports: string;
}
interface Fields {
    readonly imports?: Value;
}
const table: Table = { imports: '' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
function probe(r: Fields): void {
    if(!r.imports) console.log('missing');
    else console.log('present');
}
probe(table);
table.imports = 'yes';
probe(table);
