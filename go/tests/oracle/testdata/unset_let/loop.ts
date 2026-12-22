const reads: (() => string)[] = [];
for(let index = 0; index < 2; index += 1) {
    let count: number;
    const read = (): string => 'show ' + String(count);
    count = index;
    reads.push(read);
}
for(const read of reads) {
    console.log(read());
}
