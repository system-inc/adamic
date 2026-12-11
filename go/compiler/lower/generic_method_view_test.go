package lower

import (
	"strings"
	"testing"
)

// genericMethodAnimals are the classes every generic-method view below is written against: a Dog
// method handed a Cat reads bark off something that has none, which Node throws on.
const genericMethodAnimals = `class Animal { name = "a"; }
class Dog extends Animal { bark(): string { return "woof"; } }
class Cat extends Animal { }
`

// A generic method seen through a view whose method isn't its own type stops, on either side and through
// an interface (#q6gs98r, Language's probes g1, g4, g5, g6 and g7 on #7fd51gk, and o2, an overloaded view,
// from her attack on #q6gs98r). tsc relates a method's parameters both ways, so each of these is accepted
// there and hands a Dog method a Cat. One signature on each side is related by rule G (#7fd51gk) and
// refused at the narrowed parameter; an overload set stops unjudged.
// Ruling: Adamic.md#classes.generic-method-relation.
func TestAGenericMethodSeenThroughANarrowerViewStops(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source, want string }{
		{"g1, T unused on both sides", `interface Handler { handle<T>(x: Animal): string; }
class DogHandler { handle<T>(x: Dog): string { return x.bark(); } }
const h: Handler = new DogHandler();
console.log(h.handle(new Cat()));
`, "a function taking Dog seen as one taking Animal"},
		{"g4, T only in a callback's type", `interface Handler { handle<T>(x: Animal, f: (t: T) => string): string; }
class DogHandler { handle<T>(x: Dog, f: (t: T) => string): string { return x.bark(); } }
const h: Handler = new DogHandler();
console.log(h.handle(new Cat(), (t: number) => String(t)));
`, "a function taking Dog seen as one taking Animal"},
		{"g5, generic on the source side only", `interface Handler { handle(x: Animal): string; }
class DogHandler { handle<T>(x: Dog): string { return x.bark(); } }
const h: Handler = new DogHandler();
console.log(h.handle(new Cat()));
`, "a function taking Dog seen as one taking Animal"},
		{"g6, generic on the target side only", `interface Handler { handle<T>(x: Animal): string; }
class DogHandler { handle(x: Dog): string { return x.bark(); } }
const h: Handler = new DogHandler();
console.log(h.handle(new Cat()));
`, "a function taking Dog seen as one taking Animal"},
		{"g7, an interface seen as another", `interface Handler { handle<T>(x: Animal): string; }
interface DogHandler { handle<T>(x: Dog): string; }
class Real { handle<T>(x: Dog): string { return x.bark(); } }
const d: DogHandler = new Real();
const h: Handler = d;
console.log(h.handle(new Cat()));
`, "a function taking Dog seen as one taking Animal"},
		{"o2, an overloaded generic view", `class DogHandler { handle<T>(x: Dog): string { return x.bark(); } }
interface Handler {
	handle<T>(x: Animal): string;
	handle<T>(x: Animal, y: number): string;
}
const h: Handler = new DogHandler();
console.log(h.handle(new Cat()));
`, "stage 0 can't lower a generic method handle "},
		{
			"one class's generic method under two type arguments",
			`class Box<E> { put<T>(x: E): string { return "kept"; } }
const dogs: Box<Dog> = new Box<Dog>();
const animals: Box<Animal> = dogs;
console.log(animals.put(new Cat()));
`,
			"a function taking Dog seen as one taking Animal",
		},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(row.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, genericMethodAnimals+row.source, extension)
				if lowerSourceAsError == nil {
					test.Fatal("lowered, but a Dog method is handed a Cat through this view")
				}
				if !strings.Contains(lowerSourceAsError.Error(), row.want) {
					test.Fatalf("got %q, want %q", lowerSourceAsError, row.want)
				}
			})
		}
	}
}

// A generic method whose type is identical to the view's is the same method, so it's still judged as
// it was: Language's control g2, and a class seen through the interface it implements.
// Ruling: Adamic.md#classes.generic-method-relation.
func TestAGenericMethodSeenAsItsIdenticalTypeLowers(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source string }{
		{"g2, an honest handle<T>(x: Animal)", `interface Handler { handle<T>(x: Animal): string; }
class AnyHandler { handle<T>(x: Animal): string { return x.name; } }
const h: Handler = new AnyHandler();
console.log(h.handle(new Cat()));
`},
		{"a class seen through the interface it implements", `interface Handler { handle<T>(x: Animal): string; }
class AnyHandler implements Handler { handle<T>(x: Animal): string { return x.name; } }
const h: Handler = new AnyHandler();
console.log(h.handle(new Dog()));
`},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(row.name+extension, func(test *testing.T) {
				test.Parallel()
				if _, lowerSourceAsError := lowerSourceAs(
					test,
					genericMethodAnimals+row.source,
					extension,
				); lowerSourceAsError != nil {
					test.Fatal(lowerSourceAsError)
				}
			})
		}
	}
}

// A host method that isn't generic, seen through a view that makes it so, isn't the host's own generic
// method, so it stops as a program's does rather than taking the host exemption (Runtime's must on #q6gs98r):
// without the view's <T>, the wider parameter is refused at widenedParameters. process itself can't be
// held in a view (a namespace object used as a value stops first), so the pin holds an FSWatcher.
// Ruling: Adamic.md#classes.generic-method-relation.
func TestAHostMethodAViewMakesGenericStops(test *testing.T) {
	test.Parallel()
	for _, row := range []struct{ name, source string }{
		{"setMaxListeners", `import * as fs from 'node:fs';
const watcher = fs.watch('.');
const view: { setMaxListeners<T>(n: number | string): unknown } = watcher;
view.setMaxListeners("x");
watcher.close();
`},
	} {
		for _, extension := range []string{".a", ".ts"} {
			test.Run(row.name+extension, func(test *testing.T) {
				test.Parallel()
				_, lowerSourceAsError := lowerSourceAs(test, row.source, extension)
				if lowerSourceAsError == nil {
					test.Fatal("lowered, but the host is handed a parameter wider than its own")
				}
				if want := "a function taking number seen as one taking string | number"; !strings.Contains(
					lowerSourceAsError.Error(),
					want,
				) {
					test.Fatalf("got %q, want %q", lowerSourceAsError, want)
				}
			})
		}
	}
}
