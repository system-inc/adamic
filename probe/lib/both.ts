export let count: number;
export function describe(): string {
    return count === undefined ? 'unset' : 'set';
}
export function set(): void {
    count = 7;
}
