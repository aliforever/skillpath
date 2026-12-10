package learning

import (
	"errors"
	"fmt"
)

// ErrCycle reports that dependencies loop back on themselves.
var ErrCycle = errors.New("dependency cycle")

// orderByDeps returns keys arranged so that each one follows everything it
// depends on. keys must be unique and in preference order: whenever more
// than one key could come next, the one earliest in keys does. A
// dependency that is not in keys counts as already satisfied.
func orderByDeps[K comparable](keys []K, deps func(K) []K) ([]K, error) {
	waiting := make(map[K]bool, len(keys))
	for _, k := range keys {
		waiting[k] = true
	}
	free := func(k K) bool {
		for _, d := range deps(k) {
			if waiting[d] {
				return false
			}
		}
		return true
	}

	ordered := make([]K, 0, len(keys))
	for len(ordered) < len(keys) {
		placed := false
		for _, k := range keys {
			if waiting[k] && free(k) {
				delete(waiting, k)
				ordered = append(ordered, k)
				placed = true
				break // start over so earlier keys keep their priority
			}
		}
		if !placed {
			for _, k := range keys {
				if waiting[k] {
					return nil, fmt.Errorf("%w involving %v", ErrCycle, k)
				}
			}
		}
	}
	return ordered, nil
}
