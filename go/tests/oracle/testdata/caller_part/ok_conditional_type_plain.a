type Name<T> = [T] extends [string] ? 'text' : 'other';
function name<T>(value: T, named: Name<T>): { readonly value: T; readonly named: Name<T> } {
    return { value, named };
}
const named = name<string>('hello', 'text');
console.log(named.value + named.named);
