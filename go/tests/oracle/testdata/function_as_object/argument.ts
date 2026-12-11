// The same function handed straight to a parameter of the object type, the argument road.
interface Named {
    readonly name: string;
}
function h(v: Named): void {
    console.log(v.name);
}
h(function named(): void {});
