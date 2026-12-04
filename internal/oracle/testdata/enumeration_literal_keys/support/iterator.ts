function createSet() {
    return {
        kind: 'set' as const,
        [Symbol.iterator]: function() {
            let done = false;
            return {
                next: function() {
                    const result = { value: 1, done };
                    done = true;
                    return result;
                },
            };
        },
    };
}
export const held = createSet();
