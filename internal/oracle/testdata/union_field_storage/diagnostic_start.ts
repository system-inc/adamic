interface DiagnosticMaybe {
    readonly start: number | undefined;
}
interface DiagnosticNumber {
    readonly start: number;
}
function show(diagnostic: DiagnosticMaybe | DiagnosticNumber): void {
    console.log(String(diagnostic.start));
}
const maybe: DiagnosticMaybe = { start: undefined };
const number: DiagnosticNumber = { start: 3 };
show(maybe);
show(number);
