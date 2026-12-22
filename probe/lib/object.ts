export class Held {
    value = 3;
}
export let held: Held;
export function set(): void {
    held = new Held();
}
