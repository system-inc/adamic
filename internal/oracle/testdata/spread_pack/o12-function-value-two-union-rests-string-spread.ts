type A = number | string;
const strs: string[] = ['a', 'b'];
const show = function(...rest: A[]): void {
    for(const value of rest) console.log(`${typeof value}:${String(value)}`);
};
const tell = function(...rest: A[]): void {
    console.log(`tell:${String(rest.length)}`);
};
show(...strs);
tell(...strs);
