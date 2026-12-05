class B {
    get x(): string | undefined {
        return 'four';
    }
    set x(value: string | undefined) {}
}
const b = new B();
b.x = undefined;
console.log(String(b.x));
