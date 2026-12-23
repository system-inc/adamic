function read<T extends readonly [string | number, string | number]>(from: T): string {
    return String(from[0]) + String(from[1]);
}
const held: readonly [number, number] = [4660, 2];
console.log(read<readonly [number, number]>(held));
