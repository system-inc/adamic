function read(from: Readonly<Record<string, string | number>>, key: string): string {
    return String(from[key]);
}
const held: Readonly<Record<string, number>> = { a: 4660 };
console.log(read(held, 'a'));
