type A = number | string;
const nums: number[] = [1, 2];
const strs: string[] = ['a', 'b'];
const show = function(...rest: A[]): void {
    for(const value of rest) console.log(`${typeof value}:${String(value)}`);
};
show(...strs);
const lead = function(first: A, ...rest: number[]): void {
    console.log(`${typeof first}:${String(first)}:${String(rest.length)}`);
};
lead(7, ...nums);
