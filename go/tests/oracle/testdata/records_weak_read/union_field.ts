// A kept weak field of type object | string has a runtime membership test (#facf3me).
interface Table {
    [key: string]: number | string;
    total: number;
}
const table: Table = { total: 2 };
table['exports'] = './record.js';
interface PathFields {
    readonly total?: number;
    readonly exports?: object | string;
    readonly main?: string;
}
function exported(fields: PathFields): string {
    const entry = fields.exports;
    return typeof entry === 'string' ? entry : 'none';
}
for(const key of Object.keys(table)) console.log(key);
console.log(exported({ total: 1, exports: './fixed.js' }));
