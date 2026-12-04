type A = number | string;
const show = function(first?: A, ...rest: A[]): void {
    console.log(`${typeof first}:${String(rest.length)}`);
};
show('a', 'b');
const lead = function(...rest: number[]): void {
    console.log(String(rest.length));
};
lead(...[], 7);
