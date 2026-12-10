package learning

import (
	"errors"
	"strings"
	"testing"
)

func defaultLibrary(t *testing.T) *Library {
	t.Helper()
	lib, err := Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	return lib
}

func TestDefaultLibrary(t *testing.T) {
	lib := defaultLibrary(t)

	kinds := make(map[GoalKind]int)
	for tpl := range lib.Templates() {
		kinds[tpl.Kind]++
	}
	for _, kind := range []GoalKind{GoalRole, GoalProject, GoalStack} {
		if kinds[kind] == 0 {
			t.Errorf("no template for goal kind %q", kind)
		}
	}

	// The flagship path depends on these keys staying put.
	for _, key := range []StepKey{"go.http.fixed-json.v1", "sqlite.table.create-and-query.v1", "sqlite.go.persist-a-task.v1"} {
		if _, ok := lib.Exercise(key); !ok {
			t.Errorf("exercise %q is missing", key)
		}
	}
}

func TestLoadLibraryRejectsBadData(t *testing.T) {
	const goodExercise = `{"key":"a.v1","skill":"Golang","reaches":1,"title":"T","objective":"O","task":"K","done_when":"D","minutes":20,"needs":[]}`
	exercise := func(replace, with string) string {
		return `{"templates":[],"exercises":[` + strings.Replace(goodExercise, replace, with, 1) + `]}`
	}
	template := func(body string) string {
		return `{"exercises":[],"templates":[` + body + `]}`
	}

	tests := []struct {
		name    string
		data    string
		wantErr string
		wantIs  error
	}{
		{name: "unknown field", data: `{"templates":[],"exercises":[],"notes":1}`, wantErr: "decode library"},
		{name: "unknown skill", data: exercise(`"Golang"`, `"Gopher"`), wantIs: ErrUnknownSkill},
		{name: "reaches zero", data: exercise(`"reaches":1`, `"reaches":0`), wantIs: ErrInvalidLevel},
		{name: "reaches too high", data: exercise(`"reaches":1`, `"reaches":4`), wantIs: ErrInvalidLevel},
		{name: "too long for a session", data: exercise(`"minutes":20`, `"minutes":90`), wantErr: "outside 5 to 60"},
		{name: "blank finish line", data: exercise(`"done_when":"D"`, `"done_when":" "`), wantErr: "required"},
		{name: "unknown prerequisite", data: exercise(`"needs":[]`, `"needs":["b.v1"]`), wantErr: "unknown exercise"},
		{name: "self prerequisite", data: exercise(`"needs":[]`, `"needs":["a.v1"]`), wantIs: ErrCycle},
		{
			name:    "duplicate key",
			data:    `{"templates":[],"exercises":[` + goodExercise + `,` + goodExercise + `]}`,
			wantErr: "used twice",
		},
		{
			name:    "template kind",
			data:    template(`{"key":"t","kind":"hobby","title":"T","summary":"S","requirements":[{"skill":"Golang","target":1,"why":"W"}]}`),
			wantErr: "not role, project or stack",
		},
		{
			name:   "template target",
			data:   template(`{"key":"t","kind":"role","title":"T","summary":"S","requirements":[{"skill":"Golang","target":0,"why":"W"}]}`),
			wantIs: ErrInvalidLevel,
		},
		{
			name:    "template repeats a skill",
			data:    template(`{"key":"t","kind":"role","title":"T","summary":"S","requirements":[{"skill":"Golang","target":1,"why":"W"},{"skill":"golang","target":2,"why":"W"}]}`),
			wantErr: "required twice",
		},
	}
	catalog := defaultCatalog(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadLibrary(catalog, []byte(tt.data))
			if err == nil {
				t.Fatal("LoadLibrary succeeded, want an error")
			}
			if tt.wantIs != nil && !errors.Is(err, tt.wantIs) {
				t.Errorf("error = %v, want it to wrap %v", err, tt.wantIs)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}
