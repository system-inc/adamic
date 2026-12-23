type Sized = { readonly size?: number; readonly name: string };
function label({ size = 7, name }: Sized): string {
    return name + String(size);
}
const sizes: readonly Sized[] = [{ name: 'a' }, { name: 'b', size: 3 }];
console.log(sizes.map(label).join());
