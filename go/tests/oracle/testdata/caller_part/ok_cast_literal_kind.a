interface Token {
    readonly kind: number;
}
interface Comma {
    readonly kind: 7;
}
function token<T extends Token>(kind: number): { readonly kind: T['kind'] } {
    return { kind: kind as T['kind'] };
}
console.log(String(token<Comma>(7).kind));
