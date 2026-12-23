function make<K extends 'v'>(name: K): Record<K, string> {
    return { v: 'hello' };
}
console.log(make<'v'>('v').v.slice(1));
