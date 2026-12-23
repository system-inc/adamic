function none<T extends object>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const name: { readonly v: { readonly name?: string } } = none<{ readonly name: string }>();
const size: { readonly v: { readonly size?: number; readonly tall?: boolean } } = none<{
    readonly size: number;
    readonly tall: boolean;
}>();
console.log(`${name.v.name ?? 'none'} ${size.v.size ?? 7} ${size.v.tall ?? false}`);
