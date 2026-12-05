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
    let count = 0;
    while(!r.imports) {
        count++;
        if(count === 2) break;
    }
    console.log(String(count));
}
probe(table);
table.imports = 'yes';
probe(table);
