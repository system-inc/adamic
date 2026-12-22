function run(): void {
    var count: number;
    const read = (): string => 'show ' + String(count);
    console.log(read());
    count = 7;
    console.log(read());
}
run();
