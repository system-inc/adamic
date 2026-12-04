function run(): void {
    let x: number | undefined;
    const set = function(): void {
        x = 4;
    };
    set();
    console.log(String(x));
}
run();
