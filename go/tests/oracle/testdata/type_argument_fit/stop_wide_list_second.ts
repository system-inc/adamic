function read<U extends string | number>(from: readonly U[]): string {
    const wide: readonly (string | number)[] = from;
    return String(wide[0]);
}
console.log(read<string>(['hello']));
console.log(read<number>([1]));
