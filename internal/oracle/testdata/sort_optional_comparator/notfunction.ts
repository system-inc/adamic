import type {} from './sort-declaration.d.ts';

function sortNumbers(comparer: ((a: number, b: number) => number) | number): number[] {
    return [3, 1, 2].sort(comparer);
}
console.log(sortNumbers(1).join(','));
