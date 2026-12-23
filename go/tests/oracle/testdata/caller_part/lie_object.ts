interface Cat {
    readonly lives: number;
}
interface Dog {
    readonly name: string;
}
interface Maker<K extends Cat | Dog> {
    make<T extends { readonly pet: K }>(from: T): { readonly pet: T['pet'] };
}
const either: Maker<Cat | Dog> = { make: () => ({ pet: { lives: 9 } }) };
const made: { readonly pet: Dog } = either.make<{ readonly pet: Dog }>({ pet: { name: 'rex' } });
console.log(made.pet.name.slice(1));
