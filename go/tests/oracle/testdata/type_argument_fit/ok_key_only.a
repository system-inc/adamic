function read<T extends { readonly v: string | number }>(key: keyof T & string): string {
    return key;
}
console.log(read<{ readonly v: number }>('v'));
