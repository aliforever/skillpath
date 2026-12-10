package learning

import (
	"slices"
	"strings"
	"testing"
)

func defaultCatalog(t *testing.T) *Catalog {
	t.Helper()
	c, err := LoadCatalog(skillsJSON)
	if err != nil {
		t.Fatalf("LoadCatalog: %v", err)
	}
	return c
}

func names(skills []Skill) []string {
	out := make([]string, len(skills))
	for i, s := range skills {
		out[i] = s.Name
	}
	return out
}

func TestLoadCatalogStarterGraph(t *testing.T) {
	c := defaultCatalog(t)

	if got := c.Len(); got != 100 {
		t.Errorf("Len() = %d, want 100", got)
	}

	roots := 0
	for s := range c.All() {
		if s.Parent == "" {
			roots++
		}
	}
	if roots != 40 {
		t.Errorf("roots = %d, want 40", roots)
	}

	if !slices.IsSortedFunc(slices.Collect(c.All()), compareSkills) {
		t.Error("All() is not in name order")
	}

	for alias, name := range aliases {
		if _, ok := c.ByName(name); !ok {
			t.Errorf("alias %q points at %q, which is not in the starter graph", alias, name)
		}
	}
}

func TestCatalogTrail(t *testing.T) {
	c := defaultCatalog(t)

	tests := []struct {
		skill string
		want  []string
	}{
		{"Golang", []string{"Golang"}},
		{"Kotlin", []string{"Android", "Kotlin"}},
		{"Azure DevOps", []string{"DevOps", "Azure", "Azure DevOps"}},
	}
	for _, tt := range tests {
		t.Run(tt.skill, func(t *testing.T) {
			s, ok := c.ByName(tt.skill)
			if !ok {
				t.Fatalf("skill %q not found", tt.skill)
			}
			if got := names(c.Trail(s.ID)); !slices.Equal(got, tt.want) {
				t.Errorf("Trail = %v, want %v", got, tt.want)
			}
		})
	}

	if got := c.Trail("s:0"); got != nil {
		t.Errorf("Trail of an unknown skill = %v, want nil", got)
	}
}

func TestCatalogMatch(t *testing.T) {
	c := defaultCatalog(t)

	tests := []struct {
		name string
		text string
		want []string
	}{
		{"names in order of mention", "Build a Go API backed by SQLite", []string{"Golang", "API", "SQLite"}},
		{"alias and punctuation", "Move our service to golang, with postgres.", []string{"Golang", "PostgreSQL"}},
		{"longest phrase wins", "Ship a React Native app", []string{"React Native"}},
		{"multi-word name", "Design a REST API (with GitHub Actions)", []string{"REST API", "GitHub Actions"}},
		{"symbols survive", "Port C# code to C++ and .NET Core.", []string{"C#", "C++", ".NET Core"}},
		{"repeated mention counted once", "SQL, more SQL, sql", []string{"SQL"}},
		{"design as a verb is skipped", "Design a schema in SQL", []string{"SQL"}},
		{"lower-case go is English", "I want to go faster", nil},
		{"no skills", "Become a better mentor", nil},
		{"empty", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := names(c.Match(tt.text)); !slices.Equal(got, tt.want) {
				t.Errorf("Match(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

func TestLoadCatalogRejectsBadGraphs(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantErr string
	}{
		{"not JSON", `nope`, "decode skill graph"},
		{"unknown field", `[{"id":1,"name":"A","parent_id":null,"weight":2}]`, "decode skill graph"},
		{"trailing data", `[] []`, "decode skill graph"},
		{"blank name", `[{"id":1,"name":" ","parent_id":null}]`, "has no name"},
		{"duplicate id", `[{"id":1,"name":"A","parent_id":null},{"id":1,"name":"B","parent_id":null}]`, "listed twice"},
		{"duplicate name", `[{"id":1,"name":"A","parent_id":null},{"id":2,"name":"a","parent_id":null}]`, "used twice"},
		{"unknown parent", `[{"id":1,"name":"A","parent_id":9}]`, "unknown parent"},
		{"parent loop", `[{"id":1,"name":"A","parent_id":2},{"id":2,"name":"B","parent_id":1}]`, "its own ancestor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadCatalog([]byte(tt.data))
			if err == nil {
				t.Fatal("LoadCatalog succeeded, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}
