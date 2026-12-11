interface OptionText {
    readonly type: 'string';
}
interface OptionMap {
    readonly type: ReadonlyMap<string, string>;
}
interface DiagnosticMaybe {
    readonly start: number | undefined;
}
interface DiagnosticNumber {
    readonly start: number;
}

function show(option: OptionText | OptionMap): string {
    const value = option.type;
    return typeof value === 'string' ? value : String(value.size);
}
const text: OptionText = { type: 'string' };
const map: OptionMap = { type: new Map<string, string>() };
const maybe: DiagnosticMaybe = { start: undefined };
const number: DiagnosticNumber = { start: 3 };
console.log(show(text));
console.log(show(map));
console.log(String(maybe.start));
console.log(String(number.start));
