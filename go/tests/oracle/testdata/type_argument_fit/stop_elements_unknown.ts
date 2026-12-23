function read<T extends readonly unknown[]>(from: T): string {
    return String(from[0]);
}
const list: readonly number[] = [1, 2];
console.log(read(list));
