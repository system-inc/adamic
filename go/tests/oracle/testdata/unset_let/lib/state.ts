class Held {
    value = 3;
}
export let count: number;
export let held: Held;
export function describe(): string {
    return count === undefined ? 'unset' : 'set ' + String(count);
}
export function assign(): void {
    count = 7;
    held = new Held();
}
