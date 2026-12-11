// A library mapped type over a program shape is no callable library target (Compiler's probe on #ppkjh2p).
interface Shape {
    readonly name: string;
}
const fn = function named(): void {};
const p: Readonly<Shape> = fn;
console.log(p.name);
