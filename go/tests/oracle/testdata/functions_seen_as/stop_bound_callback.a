function read<T extends { readonly each: (take: (value: string | number) => void) => void }>(from: T): void {
    from.each((value) => {
        console.log(String(value));
    });
}
const one: { readonly each: (take: (value: number) => void) => void } = {
    each: (take) => {
        take(1);
    },
};
read(one);
