type SignatureValue = string | [signature: string];
interface Table {
    [key: string]: number | SignatureValue;
    outSignature: string;
}
interface Signature {
    readonly outSignature?: SignatureValue;
}
function stored(value: SignatureValue): SignatureValue {
    return value;
}
function probe(o: Signature | undefined): void {
    if(o?.outSignature && true) console.log('present');
    else console.log('missing');
}
const table: Table = { outSignature: '' };
table['out' + 'Signature'] = stored(['signature']);
for(const key of Object.keys(table)) console.log(key);
probe(table);
probe(undefined);
