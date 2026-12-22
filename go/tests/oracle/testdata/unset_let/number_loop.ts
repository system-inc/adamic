let total: number;
function add(by: number): void {
    total = total + by;
}
total = 0;
for(let index = 0; index < 3; index += 1) {
    add(index);
}
total++;
total += 2;
console.log(String(total));
