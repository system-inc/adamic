function read<T extends readonly unknown[]>(from: T): string {
    return String(from[0]);
}
const list: readonly string[] = ['a'];
console.log(read(list));
