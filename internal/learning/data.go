package learning

import _ "embed"

// skillsJSON is the organisers' skill graph, unchanged from the starter kit.
//
//go:embed data/skills.json
var skillsJSON []byte

// libraryJSON holds the authored exercises and goal templates.
//
//go:embed data/library.json
var libraryJSON []byte
