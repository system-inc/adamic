class Counted {
    readonly kind = 'a';
    constructor(readonly v: number) {}
}
class Named {
    readonly kind = 'b';
    constructor(readonly v: string) {}
}
function put(one: Counted | Named): string {
    const next = { ...one, v: true };
    return next.kind + String(next.v);
}
console.log(put(new Counted(4660)) + put(new Named('s')));
