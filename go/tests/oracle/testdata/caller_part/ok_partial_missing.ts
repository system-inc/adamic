function some<T extends { readonly v: string }>(from: T, give: boolean): Partial<T> | undefined {
    return give ? {} : undefined;
}
console.log(String(some<{ readonly v: string }>({ v: 'hello' }, true)?.v === undefined));
