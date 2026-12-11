import { propertyOf } from './hostErrors.ts';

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
function make(item: MetadataElement): MutableNodeArray<MetadataElement> {
    const array = [item] as MutableNodeArray<MetadataElement>;
    array.pos = 0;
    array.end = 1;
    array.hasTrailingComma = false;
    array.transformFlags = 0;
    return array;
}
const item: MetadataElement = { kind: 1 };
const withInput = make(item);
withInput.input = 'text';
console.log(String(propertyOf(withInput, 'input')));
console.log(typeof propertyOf(withInput, 'indices'));

const withIndices = make(item);
withIndices.indices = 'metadata';
console.log(typeof propertyOf(withIndices, 'input'));
console.log(String(propertyOf(withIndices, 'indices')));
