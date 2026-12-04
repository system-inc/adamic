type Value = string | number | null | object;
interface Table { [key: string]: Value; exports: string }
interface Fields { readonly exports?: Value }
function stored(value: Value): Value { return value; }
function probe(r: Fields): void {
    if ((r.exports) === (undefined) || (r.exports) === (null)) console.log("nullish");
    else if ((undefined) !== (r.exports) && (r.exports) !== (null)) console.log("value");
}
const table: Table = { exports: "" };
table["extra"] = 2;
for (const key of Object.keys(table)) console.log(key);
probe({});
table["ex" + "ports"] = stored(7);
probe(table);
table["ex" + "ports"] = stored(null);
probe(table);
