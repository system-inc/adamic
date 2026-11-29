interface Named {
    readonly name: string;
}
function h(v: Named | "named" | undefined): void {
    if (typeof v === "string") {
        const only: "named" = v;
        console.log(only === "named" ? "literal" : "other");
        return;
    }
    console.log(v === undefined ? "undefined" : v.name);
}
const fn: Named | undefined = function named(): void {};
h(fn);
