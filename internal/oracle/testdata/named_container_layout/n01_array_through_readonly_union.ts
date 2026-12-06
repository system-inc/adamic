const nums: number[] = [0, 1];
const view: readonly (number | string)[] = nums;
for(const x of view) {
    console.log(String(x));
}
