interface Fields {
    f: string | number | (() => number);
}
interface Table {
    [key: string]: number | string | boolean | undefined;
    f: string;
}
class Method {
    f(): number {
        return 1;
    }
}
console.log(String(new Method().f()));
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
