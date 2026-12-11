package fresh

type Verdict uint8

func (verdict Verdict) String() string { return [...]string{"Unknown", "Proven", "Refused"}[verdict] }
