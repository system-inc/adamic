function run(): void {
    let count: number;
    count = 7;
    show();
    function show(): void {
        console.log('show ' + String(count));
    }
}
run();
