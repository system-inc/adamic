package ir

// IntlCollatorNew is new Intl.Collator(locale, { usage: "sort", sensitivity: "variant", numeric: true }),
// tsc's one collator (core.ts:2100, #zjndrx5). Locale is a string or undefined, borrowed for the call. The
// result is a host object holding the locale and its compare, a closure the runtime makes, bound to the
// collator by construction as ECMA-402 says; a call of it stops in IntlCollatorCompareStop's words on
// both backends. A defined locale stops at construction, in IntlCollatorLocaleStop's.
type IntlCollatorNew struct{ Locale Expression }

func (IntlCollatorNew) Type() Type { return Object }

func (IntlCollatorNew) node() {}
