// tsc's core.ts some (TypeScript 6.0.3, as tsc_version_zero.ts copies it): its first overload claims
// readonly T[] and answers false for an empty array, so its false side lies there. The call is checked.
// The false branch's only read is a shorthand property, { items }, a declaration name that reads items.
function some<T>(array: readonly T[] | undefined): array is readonly T[];
function some<T>(array: readonly T[] | undefined, predicate: (value: T) => boolean): boolean;
function some<T>(array: readonly T[] | undefined, predicate?: (value: T) => boolean): boolean {
    if(array !== undefined) {
        if(predicate !== undefined) {
            for(let i = 0; i < array.length; i++) {
                if(predicate(array[i]!)) {
                    return true;
                }
            }
        }
        else {
            return array.length > 0;
        }
    }
    return false;
}

function kind(items: readonly string[] | undefined): string {
    if(!some(items)) {
        const holder = { items };
        return typeof holder.items;
    }
    return 'some';
}

console.log(kind(['a']));
console.log(kind([]));
