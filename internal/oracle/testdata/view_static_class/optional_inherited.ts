// #24kvb6k: an optional field the class only inherits as a data static from its base. Node reads the base's
// value through the prototype chain, and so does the view's walk, so it reads 6, never absent.
interface Root {
    readonly kind: 'Holder';
}
interface Inner {
    readonly tag: 'I';
    readonly extra?: number;
}
interface Viewed extends Root {
    readonly value: Inner;
}
class Base {
    static readonly tag = 'I' as const;
    static readonly extra: number = 6;
}
class Sub extends Base {
    static override readonly tag = 'I' as const;
}
const raw = { kind: 'Holder' as const, value: Sub };
const base: Root = raw;
const viewed = base as Viewed;
console.log('before');
console.log(String(viewed.value.extra));
