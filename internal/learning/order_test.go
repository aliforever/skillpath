package learning

import (
	"errors"
	"slices"
	"testing"
)

func TestOrderByDeps(t *testing.T) {
	tests := []struct {
		name string
		keys []string
		deps map[string][]string
		want []string
	}{
		{
			name: "no dependencies keeps the given order",
			keys: []string{"c", "a", "b"},
			want: []string{"c", "a", "b"},
		},
		{
			name: "a dependency moves ahead of its dependant",
			keys: []string{"api", "table", "handler"},
			deps: map[string][]string{"api": {"table", "handler"}},
			want: []string{"table", "handler", "api"},
		},
		{
			name: "preferred key goes as early as its dependencies allow",
			keys: []string{"c", "a", "b"},
			deps: map[string][]string{"c": {"b"}},
			want: []string{"a", "b", "c"},
		},
		{
			name: "a dependency outside the keys is already satisfied",
			keys: []string{"b"},
			deps: map[string][]string{"b": {"finished"}},
			want: []string{"b"},
		},
		{
			name: "empty",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := orderByDeps(tt.keys, func(k string) []string { return tt.deps[k] })
			if err != nil {
				t.Fatalf("orderByDeps: %v", err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("order = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOrderByDepsCycle(t *testing.T) {
	deps := map[int][]int{1: {2}, 2: {3}, 3: {1}}
	_, err := orderByDeps([]int{0, 1, 2, 3}, func(k int) []int { return deps[k] })
	if !errors.Is(err, ErrCycle) {
		t.Fatalf("error = %v, want ErrCycle", err)
	}
}
