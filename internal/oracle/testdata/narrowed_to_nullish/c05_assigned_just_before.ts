let best: number | undefined;
const pick = (): void => {
    best = 1;
};
pick();
best = undefined;
console.log(`${best === undefined}`);
