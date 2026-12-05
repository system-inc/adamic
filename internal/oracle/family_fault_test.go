package oracle

// A familyFault is a way a family's tests fail to run every case exactly once, in exactly one test.
type familyFault int

func (fault familyFault) String() string {
	return [...]string{"", "a test missing", "a case repeated", "a case omitted", "a solo misnamed"}[fault]
}
