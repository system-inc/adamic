function read<T extends Readonly<Record<string, string | number>>>(from: T, key: string): string {
    return String(from[key]);
}
const held: Readonly<Record<string, number>> = { a: 4660 };
console.log(read<Readonly<Record<string, number>>>(held, 'a'));
