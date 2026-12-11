class State {
    static value: number = undefined!;
    static text: string = null!;
}
State.value = 0;
State.text = ''.repeat(2);
console.log(`${State.value} ${State.text.length}`);
class Derived extends State {}
console.log(`${Derived.value} ${Derived.text.length}`);
