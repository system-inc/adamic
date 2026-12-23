const held: { readonly v: number } = { v: 4660 };
function read<T extends { readonly v: string | number }>(give: () => T): string {
    return String(give().v);
}
console.log(read<{ readonly v: number }>(() => held));
