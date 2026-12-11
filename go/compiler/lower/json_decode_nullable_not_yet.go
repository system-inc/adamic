package lower

// Keep the language-level NotYet classification while adding this decoder's concrete fix.
type jsonDecodeNullableNotYet struct{ NotYet }

func (yet *jsonDecodeNullableNotYet) Error() string {
	return yet.NotYet.Error() +
		"\nfix: nullable JSON fields come with the representation of T | null; decode the field as a discriminated union or leave it out"
}

func (yet *jsonDecodeNullableNotYet) Unwrap() error { return &yet.NotYet }
