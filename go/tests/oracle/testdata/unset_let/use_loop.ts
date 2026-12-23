const reads: (() => string)[] = [];
for(let index = 0; index < 2; index += 1) {
    let count: number;
    reads.push((): string => 'show ' + String(count));
    if(index === 1) {
        count = index;
    }
}
console.log('before');
for(const read of reads) {
    console.log(read());
}
