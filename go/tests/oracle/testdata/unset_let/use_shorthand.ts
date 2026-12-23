let count: number;
function pack(): { count: number } {
    return { count };
}
console.log('before');
const made = pack();
count = 4;
console.log(String(made.count));
