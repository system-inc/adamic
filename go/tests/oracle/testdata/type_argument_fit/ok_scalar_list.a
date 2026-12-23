function read<T extends string | number>(from: readonly T[]): string {
    return from.map((one) => String(one)).join();
}
console.log(read([1, 2]));
console.log(read(['a', 'b']));
