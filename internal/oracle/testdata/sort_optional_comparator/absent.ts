function sortNumbers(comparer?: (a: number, b: number) => number): number[] {
    return [3, 1, 2].sort(comparer);
}
console.log("before sort");
console.log(sortNumbers().join(","));
