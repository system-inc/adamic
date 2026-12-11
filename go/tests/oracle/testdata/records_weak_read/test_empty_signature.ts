interface Table {
    [key: string]: number | string;
    outSignature: string;
}
interface Signature {
    readonly outSignature?: string | [signature: string];
}
function probe(o: Signature | undefined): void {
    if(o?.outSignature && true) console.log('present');
    else console.log('missing');
}
const table: Table = { outSignature: '' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
probe(table);
table.outSignature = 'signature';
probe(table);
