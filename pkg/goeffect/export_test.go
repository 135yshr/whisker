package goeffect

import "slices"

// ContainedNames are the names containedPackages lists of each package.
func ContainedNames() map[string][]string {
	out := map[string][]string{}
	for path, c := range containedPackages {
		out[path] = slices.Concat(c.only, c.not, c.types, c.notTypes, c.gives)
	}
	return out
}
