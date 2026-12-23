let count: number;
function next(): void {
    count += 1;
}
console.log('before');
next();
count = 7;
console.log(String(count));
