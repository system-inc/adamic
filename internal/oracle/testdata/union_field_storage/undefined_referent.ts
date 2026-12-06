interface TextOption {
    readonly type: string | undefined;
}
interface MapOption {
    readonly type: ReadonlyMap<string, string>;
}

function read(option: TextOption | MapOption): string {
    const value = option.type;
    if(typeof value === 'string') return value;
    return value === undefined ? 'undefined' : String(value.size);
}

const text: TextOption = { type: undefined };
const map: MapOption = { type: new Map<string, string>() };
console.log(read(text));
console.log(read(map));
