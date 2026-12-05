interface Fields {
    f: string | number | { x: number } | null;
}
interface Table {
    [key: string]: number | string | boolean | undefined;
    f: string;
}
class Method {
    f: { x: number } | null = null;
}
const unused = new Method();
function supplied(callback: () => Fields): Fields {
    return callback();
}
function probe(e: Fields, chosen: string | number): void {
    e.f = chosen;
    console.log(e.f ? 'present' : 'absent');
}
const table: Table = { f: 'record' };
table['extra'] = 2;
for(const key of Object.keys(table)) console.log(key);
probe(
    supplied(() => ({ f: 1 })),
    2,
);
