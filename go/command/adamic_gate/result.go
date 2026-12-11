package main

type result struct {
	Package, Test, Action, Output string
	Reason                        string `json:",omitempty"`
	Seconds                       float64
}

func (result result) key() string { return result.Package + "::" + result.Test }
