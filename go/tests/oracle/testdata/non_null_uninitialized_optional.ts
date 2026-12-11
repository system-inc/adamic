class State {
    value?: number = undefined!;
}
const state = new State();
console.log(`${state.value ?? -1}`);
