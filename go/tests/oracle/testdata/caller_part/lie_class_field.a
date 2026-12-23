class Box<T extends { readonly v: string | number }> {
    held: T['v'];
    constructor(from: T) {
        this.held = from.v;
    }
    reset(): void {
        this.held = 4660;
    }
}
const box = new Box<{ readonly v: string }>({ v: 'hello' });
box.reset();
console.log(box.held.slice(1));
