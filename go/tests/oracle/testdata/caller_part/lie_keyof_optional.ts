function key<T extends { readonly v?: number; readonly w: number }>(from: T): { readonly name: keyof T } {
    return { name: 'v' };
}
const got: { readonly name: 'w' } = key<{ readonly w: number }>({ w: 7 });
console.log(got.name === 'w' ? 'w' : got.name + 'other');
