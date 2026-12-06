// builder.ts's shape: data?.sourceMapUrlPos, read through ?. on a weak type that may be undefined.
// An undefined receiver reads undefined before its storage is asked about. Fixed objects only, as in
// optional_plain.ts.
interface Table {
    [key: string]: number | string;
    total: number;
}
const table: Table = { total: 2 };
table['sourceMapUrlPos'] = 40;
interface WriteData {
    readonly total?: number;
    readonly sourceMapUrlPos?: number;
}
function position(data: WriteData | undefined): string {
    return String(data?.sourceMapUrlPos);
}
for(const key of Object.keys(table)) console.log(key);
console.log(position({ total: 1, sourceMapUrlPos: 7 }));
console.log(position(undefined));
