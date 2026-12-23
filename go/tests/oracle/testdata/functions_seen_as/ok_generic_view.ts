function count(): number {
    return 1;
}
const seen: <T>(from: T) => number = count;
console.log(String(seen('a')));
