function run(): void {
    let value: number | string;
    const read = (): string => typeof value;
    console.log(read());
    value = 1;
    console.log(read());
    value = 'x';
    console.log(read());
}
run();
