let items: number[];
function plain(value: number): void {
    items.push(value);
}
console.log('before');
plain(2);
items = [];
