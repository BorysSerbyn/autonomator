package engine

import "slices"

type providerSetUp struct {
	name    string
	enabled bool
}

type setUpAs func(provider string) (is providerSetUp, there bool)

func among(all []providerSetUp) setUpAs {
	return func(provider string) (is providerSetUp, there bool) {
		if i := slices.IndexFunc(all, func(p providerSetUp) bool { return p.name == provider }); i >= 0 {
			return all[i], true
		}
		return is, false
	}
}

func whichAreSetUp(each []*providerSetUp) (all []providerSetUp) {
	for _, p := range each {
		if p != nil {
			all = append(all, *p)
		}
	}
	return all
}
