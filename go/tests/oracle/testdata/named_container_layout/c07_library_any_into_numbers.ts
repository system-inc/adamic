const v: readonly number[] = Object.values({ a: 1, b: 2 } as {});
let sum = 0;
for(const x of v) {
    sum += x;
}
console.log(String(sum));
