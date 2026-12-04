/*
 * Part of the port of cohere's internal/gitignore/glob.go to Adamic 0.1: the set of pattern positions a
 * match has reached. glob.ts says what the port is.
 */

// glob.go: positionSet, a set over a glob's positions, and its add, has and clear. The Go's is a bit set
// of words; here it is an array of booleans.
export class PositionSet {
    readonly #positions: boolean[];

    constructor(size: number) {
        this.#positions = Array.from({ length: size }, () => false);
    }

    add(position: number): void {
        this.#positions[position] = true;
    }

    has(position: number): boolean {
        return this.#positions[position] === true;
    }

    clear(): void {
        this.#positions.fill(false);
    }
}
