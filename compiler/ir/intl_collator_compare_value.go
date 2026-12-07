package ir

// IntlCollatorCompareValue is a new collator's compare read as a value, not called (#9tw2b9z, F19):
// `new Intl.Collator(...).compare`, tsc's comparer at core.ts:2116. Collator is that IntlCollatorNew
// itself, which lowering admits as the only receiver (Runtime's ruling, (b)), so the value is the
// collator's own bound compare by allocation, with no other holder to tell apart. Natively it's the
// #compare closure, owned, the collator borrowed for the read; on JavaScript, the stand-in's getter
// bound to its collator. A call of it stops as compare's does.
type IntlCollatorCompareValue struct{ Collator Expression }

func (IntlCollatorCompareValue) Type() Type { return Closure }

func (IntlCollatorCompareValue) node() {}
