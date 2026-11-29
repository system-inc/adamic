import { readFileSync } from "node:fs";
interface Table { [key: string]: number | string | boolean | undefined; name: string }
interface Fields { readonly name?: string | number }
function weak(e: Fields): void { console.log(String(e.name)); }
const table: Table = { name: "record" };
table["extra"] = 2;
for (const key of Object.keys(table)) console.log(key);
try {
    readFileSync("/nonexistent-adamic-weak-read/file", "utf8");
} catch (e) {
    if (e instanceof Error) {
        e.name = "caught";
        weak(e);
    }
}
weak(table);
