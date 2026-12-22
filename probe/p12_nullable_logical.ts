class Held {
    value = 3;
}
function run(): void {
    let text: string | null;
    let held: Held | null;
    const readText = (): string => (text ??= 'made');
    const readHeld = (): Held => (held ||= new Held());
    console.log(readText() + ' ' + String(readHeld().value));
    text = null;
    held = null;
    console.log(readText() + ' ' + String(readHeld().value));
}
run();
