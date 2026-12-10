package advisor

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on model-written text, in characters.
const (
	maxReason   = 500
	maxExercise = 1000
	maxDoneWhen = 300
)

// InvalidError reports a proposal the plan does not allow. Problem is
// written for the learner and contains nothing the model wrote.
type InvalidError struct {
	Problem string
}

func (e *InvalidError) Error() string { return "invalid proposal: " + e.Problem }

// Validate checks a proposal against the request it answers and returns
// it in normal form. A schema can guarantee the proposal's shape; only
// this check can guarantee that it is a legal move in this learner's plan.
func Validate(req Request, p Proposal) (Proposal, error) {
	if p.Action != ActionKeep && p.Action != ActionPromote {
		return Proposal{}, &InvalidError{"it chose an action that does not exist"}
	}
	chosen, ok := req.candidate(p.Step)
	if !ok {
		return Proposal{}, &InvalidError{"it chose a step that is not ready yet"}
	}
	current, ok := req.candidate(req.Current)
	if !ok {
		return Proposal{}, ErrNothingReady
	}

	switch {
	case p.Action == ActionKeep && chosen.Key != current.Key:
		return Proposal{}, &InvalidError{"it said to keep the current step but named a different one"}
	case p.Action == ActionPromote && chosen.Key == current.Key:
		// Promoting the step that is already first is keeping it.
		p.Action = ActionKeep
	case p.Action == ActionPromote && !req.fits(chosen) && req.fits(current):
		return Proposal{}, &InvalidError{fmt.Sprintf(
			"it chose %q, which takes about %d minutes and does not fit your %d-minute session",
			chosen.Title, chosen.Minutes, req.SessionMinutes)}
	}

	var err error
	if p.Reason, err = cleanText("reason", p.Reason, maxReason); err != nil {
		return Proposal{}, err
	}
	if p.Exercise, err = cleanText("exercise", p.Exercise, maxExercise); err != nil {
		return Proposal{}, err
	}
	if p.DoneWhen, err = cleanText("finish line", p.DoneWhen, maxDoneWhen); err != nil {
		return Proposal{}, err
	}
	return p, nil
}

// visible reports whether r leaves a mark on the page. Zero-width and
// formatting characters do not, so text made only of them is empty.
func visible(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) }

func cleanText(field, text string, limit int) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	unprintable := func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }
	switch {
	case strings.ContainsFunc(text, unprintable):
		return "", &InvalidError{"its " + field + " contained characters that cannot be shown"}
	case !strings.ContainsFunc(text, visible):
		return "", &InvalidError{"it left the " + field + " empty"}
	case utf8.RuneCountInString(text) > limit:
		return "", &InvalidError{fmt.Sprintf("its %s was longer than %d characters", field, limit)}
	}
	return text, nil
}
