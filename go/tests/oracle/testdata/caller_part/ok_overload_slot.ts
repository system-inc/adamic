interface Writer {
    readonly read: <T extends { readonly v: string | number }>(from: T) => T['v'] | undefined;
    readonly emit: { (text: string): string; (text: string, times: number): string };
}
function emit(text: string, times?: number): string {
    return text.repeat(times ?? 1);
}
const writer: Writer = { read: () => undefined, emit };
console.log(writer.emit('a') + writer.emit('b', 2));
