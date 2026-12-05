// Representative member-count fixture. Not the full compiler interfaces.
interface StringOption {
    readonly kind: 1;
    readonly text: string;
    readonly payload: { readonly label: string };
    readonly note?: string;
}
interface NumberOption {
    readonly kind: 2;
    readonly child: { readonly label: string };
    readonly payload: { readonly label: string };
    readonly note?: string;
}
interface BooleanOption {
    readonly kind: 3;
    readonly child: { readonly label: string };
    readonly payload: { readonly label: string };
    readonly note?: string;
}
interface CustomOption {
    readonly kind: 4;
    readonly child: { readonly label: string };
    readonly payload: { readonly label: string };
    readonly note?: string;
}
interface TsConfigOnlyOption {
    readonly flavor: 5;
    readonly child: { readonly label: string };
    readonly payload: { readonly label: string };
    readonly note?: string;
}
type Target = StringOption | NumberOption | BooleanOption | CustomOption | TsConfigOnlyOption;
interface Holder {
    readonly kind: 'Holder';
    readonly value: Target;
}
const raw = { kind: 'Holder' as const, value: { kind: 1, text: 'name', payload: { label: true } } };
const base: { readonly kind: 'Holder' } = raw;
const view = base as Holder;
const value = view.value;
console.log(`${value.payload.label}`);
