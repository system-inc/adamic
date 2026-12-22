function run(): void {
    let count: number;
    console.log('before');
    show();
    count = 7;
    function show(): void {
        console.log('show ' + String(count));
    }
}
run();
