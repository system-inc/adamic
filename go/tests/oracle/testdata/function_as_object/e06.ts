interface Named {
    readonly name: string;
}
function h(v: Named | undefined): void {
    console.log(v === undefined ? 'undefined' : v.name);
}
const fn: Named | undefined = function named(): void {};
h(fn);
