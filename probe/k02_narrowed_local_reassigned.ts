type Wide = { readonly v: readonly number[] | string | null };
type Loose = { readonly v: readonly number[] | string | null | undefined };
type Bare = { readonly v: readonly number[] | null };
const held: Bare = { v: null };
const full: Bare = { v: [1, 2] };
let value: readonly number[] | string | null = [1];
function put(): void { value = null; }
function read(): string {
    if (typeof value === 'string') return value;
    put();
    const seen: readonly number[] | null = value;
    return seen === null ? 'null' : String(seen.length);
}
console.log(read());
