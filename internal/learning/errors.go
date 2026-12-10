package learning

import "errors"

var (
	// ErrUnknownSkill reports a skill that is in neither the catalog nor
	// the learner's own skills.
	ErrUnknownSkill = errors.New("unknown skill")
	// ErrInvalidLevel reports a level outside the defined range.
	ErrInvalidLevel = errors.New("level out of range")
	// ErrDuplicateSkill reports a skill listed more than once.
	ErrDuplicateSkill = errors.New("skill listed twice")
)
