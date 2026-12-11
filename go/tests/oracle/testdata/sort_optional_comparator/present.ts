type Comparer = (a: number, b: number) => number;
function makeArray(): number[] {
    console.log('receiver');
    return [3, 1, 2];
}
function readComparer(comparer?: Comparer): Comparer | undefined {
    console.log('comparator');
    return comparer;
}
function sortNumbers(comparer?: (a: number, b: number) => number): number[] {
    return makeArray().sort(readComparer(comparer));
}
console.log(sortNumbers((a, b) => b - a).join(','));
