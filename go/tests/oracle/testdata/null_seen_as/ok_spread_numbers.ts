function all(...every: readonly (string | number)[]): string {
    return every.map((one) => String(one)).join();
}
const numbers: readonly number[] = [4660, 1];
console.log(all(...numbers));
