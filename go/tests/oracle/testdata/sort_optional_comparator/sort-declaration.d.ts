// This probe reaches the lowering check for a union with a non-callable member.
export {};
declare global {
    interface Array<T> {
        sort(compareFn: ((a: T, b: T) => number) | number): this;
    }
}
