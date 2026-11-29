interface Named {
    readonly name: string;
}
function h(v: Named | "named" | undefined): void {
    if (typeof v === "string") {
        console.log("literal " + v);
        return;
    }
    console.log(v === undefined ? "undefined" : v.name);
}
const fn: Named = function named(): void {};
h(fn);
