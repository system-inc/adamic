interface MetadataElement {
    kind: number;
}
interface MutableNodeArray<T extends MetadataElement> extends Array<T> {
    pos: number;
    end: number;
    hasTrailingComma: boolean;
    transformFlags: number;
    input?: string;
    indices?: string;
}
function read(value: unknown, key: string): unknown {
    if(value === null || value === undefined) throw new TypeError('nullish');
    return Reflect.get(Object(value), key, value);
}
const item: MetadataElement = { kind: 1 };
const array = [item] as MutableNodeArray<MetadataElement>;
array.pos = 0;
array.end = 1;
array.hasTrailingComma = false;
array.transformFlags = 0;
array.input = 'text';
array.indices = 'metadata';
console.log(String(read(array, 'indices')));
