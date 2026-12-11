function fill(): void {
    later ??= 4;
}
let later: number | undefined = undefined;
fill();
console.log(String(later));
