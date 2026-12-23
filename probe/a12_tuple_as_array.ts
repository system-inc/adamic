function read<T extends readonly (string | number)[]>(from: T): string {
    let text = '';
    for (const one of from) text += String(one);
    return text;
}
const held: readonly [number, string] = [4660, 'a'];
console.log(read<readonly [number, string]>(held));
