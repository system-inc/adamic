type One = { readonly kind: 'a'; readonly run: number } | { readonly kind: 'b'; readonly run: string };
function put(one: One): string {
    const next = {
        ...one,
        run(): string {
            return 'ran';
        },
    };
    return next.kind + next.run();
}
console.log(put({ kind: 'a', run: 4660 }) + put({ kind: 'b', run: 's' }));
