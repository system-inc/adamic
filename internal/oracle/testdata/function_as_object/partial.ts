// A Partial of a program shape the function shares length with, so tsc relates them (#ppkjh2p).
interface Shape {
    name: string;
    length: number;
}
const fn = function named(): void {};
const p: Partial<Shape> = fn;
console.log(String(p.name));
