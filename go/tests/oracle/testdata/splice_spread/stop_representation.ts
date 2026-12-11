// A spread whose elements have another representation from the array's, functions into objects that have a
// name, stops where each function is seen as such an object (#ppkjh2p), ahead of push's stop (#p1qw4kf).
const named: { readonly name: string }[] = [{ name: 'a' }];
const callbacks: (() => number)[] = [() => 1, () => 2];
named.splice(1, 0, ...callbacks);
console.log(String(named.length));
