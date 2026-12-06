package regexp

type storedPropertyProvider struct{ data PropertySet }

func (provider storedPropertyProvider) Lookup(string) (PropertySet, error) { return provider.data, nil }
