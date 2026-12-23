function run(): void {
    try {
        show();
    }
    catch(error) {
        console.log(error instanceof Error ? error.message : 'other');
    }
    let count: number;
    count = 7;
    show();
    function show(): void {
        console.log('show ' + String(count));
    }
}
run();
