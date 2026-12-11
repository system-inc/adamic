package main

type unit struct {
	Package string
	Test    string
	Shard   int
	Seconds float64
}

func (unit unit) key() string { return unit.Package + "::" + unit.Test }
