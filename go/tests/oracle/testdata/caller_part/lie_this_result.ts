class Box {
    readonly v: string | number = 7;
    make(): this['v'] {
        return 4660;
    }
}
class Named extends Box {
    override readonly v: string = 'hello';
}
console.log(new Named().make().slice(1));
