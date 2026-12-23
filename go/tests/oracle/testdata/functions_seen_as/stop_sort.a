function by(left: { readonly v: string | number }, right: { readonly v: string | number }): number {
    return String(left.v) < String(right.v) ? -1 : 1;
}
const list: readonly { readonly v: number }[] = [{ v: 1 }, { v: 2 }];
console.log(
    [...list]
        .sort(by)
        .map((one) => String(one.v))
        .join(),
);
