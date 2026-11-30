// A Map through { readonly size: number }: lowering stops it where it's passed, before the spread, since that type
// is a collection view and the spread is a use no view allows (#8vcnjma; #k7g6f9h's storage pins). checkLibrarySpreads would
// refuse the spread too, so a Map never reaches the run-time stop.
function copy(source: { readonly size: number }): void {
    const made = { ...source, k: 1 };
    console.log(String(JSON.stringify(made)));
}
copy({ size: 2 });
copy(new Map<string, number>([["a", 1]]));
