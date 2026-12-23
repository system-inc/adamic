function name<U extends { readonly w: number }, T extends U>(from: T, key: keyof U): keyof T {
    return key;
}
const got: 'w' = name<{ readonly w: number; readonly v?: number }, { readonly w: number }>({ w: 1 }, 'v');
console.log(got === 'w' ? 'w' : got + 'other');
