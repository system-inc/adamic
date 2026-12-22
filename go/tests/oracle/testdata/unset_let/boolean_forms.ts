let ready: boolean;
let made = 0;
function start(): boolean {
    if(!ready) {
        made += 1;
        ready = true;
    }
    return ready;
}
function both(flag: boolean): string {
    return ready && flag ? 'both' : 'not both';
}
console.log(both(true));
console.log(String(start()) + String(start()) + String(made) + both(true));
