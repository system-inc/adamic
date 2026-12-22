let total: number;
let other: number;
function bump(): number {
    return total++;
}
function next(): number {
    return ++total;
}
function least(): number {
    return (other ||= 5);
}
function put(): number {
    return (other = 9);
}
function fallback(): number {
    return total || 3;
}
function nullish(): number {
    return total ?? 4;
}
console.log(String(fallback()) + String(nullish()));
total = 1;
console.log(String(bump()) + String(next()) + String(total));
console.log(String(least()) + String(least()) + String(put()));
