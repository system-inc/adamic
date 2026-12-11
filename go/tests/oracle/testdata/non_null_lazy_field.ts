function initial(): string | undefined {
    return undefined;
}
class Frame {
    text = initial()!;
}
const frame = new Frame();
console.log('before');
console.log(`${frame.text}`);
