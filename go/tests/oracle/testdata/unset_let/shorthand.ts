let count: number;
function pack(): { count: number } {
    return { count };
}
count = 4;
console.log(String(pack().count));
