function read<U extends string | number>(from: readonly U[]): string {
    const wide: readonly (string | number)[] = from;
    let text = '';
    for (const one of wide) text += String(one);
    return text;
}
const count: readonly number[] = [4660];
console.log(read<number>(count));
