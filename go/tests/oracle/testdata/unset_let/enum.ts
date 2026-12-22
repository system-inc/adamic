enum Mode {
    Off,
    On,
}
let mode: Mode;
function on(): boolean {
    return mode === Mode.On;
}
function set(to: Mode): void {
    mode = to;
}
set(Mode.On);
console.log(String(on()));
set(Mode.Off);
console.log(String(on()));
