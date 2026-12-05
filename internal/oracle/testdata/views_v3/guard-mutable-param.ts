function add(xs: unknown[]): void {
    xs.push(7);
}
const xs = [1];
add(xs);
console.log(String(xs[1]));
