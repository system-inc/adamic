type Comparer<T> = (a: T, b: T) => number;
interface SortedReadonlyArray<T> extends ReadonlyArray<T> {
    ' __sortedArrayBrand': undefined;
}
const emptyArray: never[] = [];

export function toSorted<T>(array: readonly T[], comparer?: Comparer<T>): SortedReadonlyArray<T> {
    return (array.length === 0
        ? (emptyArray as readonly T[])
        : array.slice().sort(comparer)) as unknown as SortedReadonlyArray<T>;
}

console.log(toSorted([3, 1, 2], (a, b) => b - a).join(','));
console.log(toSorted(['c', 'a', 'b'], (a, b) => (a < b ? -1 : a > b ? 1 : 0)).join(','));
