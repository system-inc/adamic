class State {
    value: number = undefined!;
}
const state = new State();
const copy = { ...state };
console.log(`${copy.value}`);
