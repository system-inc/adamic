class Base {
    readonly v: string | number = 1;
    make(): this['v'] {
        return 4660;
    }
}
class Sub extends Base {
    override readonly v: string = 'hello';
}
console.log(new Sub().make().slice(1));
