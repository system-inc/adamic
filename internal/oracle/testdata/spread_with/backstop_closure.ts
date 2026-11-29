// A function through { readonly length: number }: stage 0 holds it as a closure where the view's readers expect an
// object, so it stops where it's passed, a function value seen as an object type without a call signature
// (#ppkjh2p), before checkLibrarySpreads would refuse the spread. A function never reaches the run-time stop.
function copy(source: { readonly length: number }): void {
    const made = { ...source, k: 1 };
    console.log(String(JSON.stringify(made)));
}
copy({ length: 2 });
copy((first: number, second: number): number => first + second);
console.log("end");
