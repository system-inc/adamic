let items: number[];
function add(value: number): void {
    (items ||= []).push(value);
}
function count(): number {
    return items ? items.length : 0;
}
console.log(String(count()));
add(1);
add(2);
console.log(String(count()));
