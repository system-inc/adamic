interface Base {
    readonly name: string;
}

interface Sized extends Base {
    readonly size: number;
}

// tsc's shape (family 188's road for createSymbolTable): a NoInfer array, its loop, called with and
// without a type argument.
function make<S extends Base = Base>(items?: readonly NoInfer<S>[]): Map<string, S> {
    const result = new Map<string, S>();
    if(items) {
        for(const item of items) {
            result.set(item.name, item);
        }
    }
    return result;
}

const sized: Sized[] = [
    { name: 'a', size: 1 },
    { name: 'b', size: 2 },
];
const bySize = make<Sized>(sized);
const second = bySize.get('b');
console.log(`make<Sized> ${bySize.size} ${second === undefined ? 'none' : second.size}`);
const plain = make([{ name: 'c' }]);
console.log(`make ${plain.size} ${plain.has('c')}`);
console.log(`make() ${make().size}`);

// NoInfer around an array, and an array of arrays.
function total<T extends Sized>(rows: NoInfer<readonly (readonly T[])[]>): number {
    let sum = 0;
    for(const row of rows) {
        for(const item of row) {
            sum += item.size;
        }
    }
    return sum;
}
console.log(`total ${total<Sized>([sized, [{ name: 'd', size: 4 }]])}`);

// NoInfer in a union.
function firstName<T extends Base>(items: readonly (NoInfer<T> | undefined)[], fallback: T): string {
    for(const item of items) {
        if(item !== undefined) {
            return item.name;
        }
    }
    return fallback.name;
}
console.log(
    `firstName ${firstName<Base>([undefined, { name: 'e' }], { name: 'f' })} ${firstName<Base>([], { name: 'g' })}`,
);

// NoInfer in an object's field.
interface Box<T> {
    readonly value: NoInfer<T>;
}
function unbox<T extends Base>(box: Box<T>): string {
    return box.value.name;
}
console.log(`unbox ${unbox<Base>({ value: { name: 'h' } })}`);
