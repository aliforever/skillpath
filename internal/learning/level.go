// Package learning holds the domain: the skill catalog, goals, the exercise
// library, and the calculation that turns a learner's skills and goal into
// an ordered plan. It does no I/O beyond decoding the data it is given.
package learning

// Level is a self-assessed proficiency in one skill. The four values are
// anchored to what the learner can do, so that two people pick the same
// level for the same ability.
type Level uint8

const (
	// LevelNew means no working experience.
	LevelNew Level = iota
	// LevelGuided means able to finish a scoped task with a guide open.
	LevelGuided
	// LevelIndependent means able to build without a guide.
	LevelIndependent
	// LevelFluent means able to diagnose problems and adapt designs.
	LevelFluent
)

// MaxLevel is the highest level a skill can be assessed at or targeted.
const MaxLevel = LevelFluent

// Valid reports whether l is one of the defined levels.
func (l Level) Valid() bool { return l <= MaxLevel }

func (l Level) String() string {
	switch l {
	case LevelNew:
		return "New"
	case LevelGuided:
		return "Guided"
	case LevelIndependent:
		return "Independent"
	case LevelFluent:
		return "Fluent"
	default:
		return "Invalid"
	}
}

// Anchor describes what a learner at this level can do.
func (l Level) Anchor() string {
	switch l {
	case LevelNew:
		return "I have not used it for real work."
	case LevelGuided:
		return "I can finish a scoped task with a guide open."
	case LevelIndependent:
		return "I can build with it without a guide."
	case LevelFluent:
		return "I can diagnose problems and adapt designs."
	default:
		return ""
	}
}
