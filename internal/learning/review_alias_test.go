package learning

import "testing"

func TestReviewGoAliasInNamedSkill(t *testing.T) {
	catalog := defaultLibrary(t).Catalog()
	match := catalog.Match("Go")
	named, ok := catalog.ByName("Go")
	if len(match) != 1 || !ok || named.ID != match[0].ID {
		t.Fatalf("goal match=%v, by name=%v %v", match, named, ok)
	}
}
