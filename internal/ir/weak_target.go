package ir

// WeakTarget is what a Weak value points to, as To: undefined once the target is freed. Present
// is a read the checker narrowed to present, which panics natively if the target was freed since
// (JavaScript would still have it; documentation/memory.md).
type WeakTarget struct {
	Value   Expression
	To      Type
	Present bool
}

func (target WeakTarget) Type() Type { return target.To }

func (WeakTarget) node() {}
