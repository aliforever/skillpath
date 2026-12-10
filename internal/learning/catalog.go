package learning

import (
	"cmp"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
)

// SkillID identifies a skill. Catalog skills keep the organisers' numeric
// ID behind a prefix; skills a learner adds use the custom prefix.
type SkillID string

const (
	catalogPrefix = "s:"
	customPrefix  = "c:"
)

// CatalogID returns the ID of the catalog skill with the given number.
func CatalogID(n int) SkillID { return SkillID(catalogPrefix + strconv.Itoa(n)) }

// CustomID returns the ID of a learner-defined skill.
func CustomID(slug string) SkillID { return SkillID(customPrefix + slug) }

// Custom reports whether the skill was added by a learner.
func (id SkillID) Custom() bool { return strings.HasPrefix(string(id), customPrefix) }

// Skill is one node of the skill graph.
type Skill struct {
	ID   SkillID
	Name string
	// Parent groups skills for browsing. It is empty for a root. It never
	// implies a prerequisite: the graph files Kotlin under Android and
	// RabbitMQ under DevOps, which is fine for navigation and wrong for
	// deciding what someone has to learn first.
	Parent SkillID
}

// Catalog is the organisers' skill graph, read-only after loading.
type Catalog struct {
	skills  []Skill // sorted by name
	byID    map[SkillID]Skill
	phrases map[string]SkillID // lower-cased names and aliases
	exact   map[string]SkillID // case-sensitive aliases
}

type rawSkill struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	ParentID *int   `json:"parent_id"`
}

// aliases are other spellings people use for catalog skills. An alias
// whose skill is absent from the loaded catalog is ignored.
var aliases = map[string]string{
	"golang":      "Golang",
	"sqlite3":     "SQLite",
	"postgres":    "PostgreSQL",
	"k8s":         "Kubernetes",
	"js":          "JavaScript",
	"ts":          "TypeScript",
	"node":        "Node.js",
	"react":       "React.js",
	"vue":         "Vue.js",
	"express":     "Express.js",
	"dotnet":      ".NET",
	"csharp":      "C#",
	"rest":        "REST API",
	"gcp":         "Google Cloud",
	"s3":          "AWS S3",
	"lambda":      "AWS Lambda",
	"tailwindcss": "Tailwind",
}

// exactAliases match only with this exact capitalisation, because the
// lower-cased word is ordinary English.
var exactAliases = map[string]string{
	"Go": "Golang",
}

// unmatched lists catalog names that Match skips because the word is far
// more often a verb than the skill. The skill can still be picked by hand.
var unmatched = map[string]bool{
	"design": true,
}

// maxPhraseWords is the longest skill name or alias, in words, that Match
// looks for.
const maxPhraseWords = 3

// LoadCatalog decodes the skill graph and checks that it is consistent.
func LoadCatalog(data []byte) (*Catalog, error) {
	raw, err := decodeStrict[[]rawSkill](data)
	if err != nil {
		return nil, fmt.Errorf("decode skill graph: %w", err)
	}

	c := &Catalog{
		skills:  make([]Skill, 0, len(raw)),
		byID:    make(map[SkillID]Skill, len(raw)),
		phrases: make(map[string]SkillID, len(raw)+len(aliases)),
		exact:   make(map[string]SkillID, len(exactAliases)),
	}
	for _, r := range raw {
		s := Skill{ID: CatalogID(r.ID), Name: strings.TrimSpace(r.Name)}
		if r.ParentID != nil {
			s.Parent = CatalogID(*r.ParentID)
		}
		if s.Name == "" {
			return nil, fmt.Errorf("skill %d has no name", r.ID)
		}
		if _, dup := c.byID[s.ID]; dup {
			return nil, fmt.Errorf("skill %d is listed twice", r.ID)
		}
		key := strings.ToLower(s.Name)
		if _, dup := c.phrases[key]; dup {
			return nil, fmt.Errorf("skill name %q is used twice", s.Name)
		}
		c.byID[s.ID] = s
		c.phrases[key] = s.ID
		c.skills = append(c.skills, s)
	}

	for _, s := range c.skills {
		if err := c.checkAncestry(s); err != nil {
			return nil, err
		}
	}

	slices.SortFunc(c.skills, compareSkills)
	for alias, name := range aliases {
		if id, ok := c.phrases[strings.ToLower(name)]; ok {
			c.phrases[alias] = id
		}
	}
	for alias, name := range exactAliases {
		if id, ok := c.phrases[strings.ToLower(name)]; ok {
			c.exact[alias] = id
		}
	}
	return c, nil
}

// checkAncestry verifies that every ancestor of s exists and that the
// parent links do not loop.
func (c *Catalog) checkAncestry(s Skill) error {
	cur := s
	for range len(c.byID) {
		if cur.Parent == "" {
			return nil
		}
		parent, ok := c.byID[cur.Parent]
		if !ok {
			return fmt.Errorf("skill %q has unknown parent %s", cur.Name, cur.Parent)
		}
		cur = parent
	}
	return fmt.Errorf("skill %q is its own ancestor", s.Name)
}

func compareSkills(a, b Skill) int {
	return cmp.Or(
		cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
		cmp.Compare(a.ID, b.ID),
	)
}

// Len returns the number of skills.
func (c *Catalog) Len() int { return len(c.skills) }

// All iterates over the skills in name order.
func (c *Catalog) All() iter.Seq[Skill] { return slices.Values(c.skills) }

// Skill returns the skill with the given ID.
func (c *Catalog) Skill(id SkillID) (Skill, bool) {
	s, ok := c.byID[id]
	return s, ok
}

// ByName returns the skill with the given name or alias, ignoring case
// except for the aliases that depend on it, such as "Go".
func (c *Catalog) ByName(name string) (Skill, bool) {
	name = strings.TrimSpace(name)
	id, ok := c.exact[name]
	if !ok {
		id, ok = c.phrases[strings.ToLower(name)]
	}
	if !ok {
		return Skill{}, false
	}
	return c.byID[id], true
}

// Trail returns the skill's ancestors from the root down, ending with the
// skill itself. It is for breadcrumbs.
func (c *Catalog) Trail(id SkillID) []Skill {
	var trail []Skill
	for s, ok := c.byID[id]; ok; s, ok = c.byID[s.Parent] {
		trail = append(trail, s)
	}
	slices.Reverse(trail)
	return trail
}

// Match finds the catalog skills named in free text, in order of first
// mention. It recognises whole names and known aliases only, so the result
// is a list of suggestions to confirm, never an interpretation of the text.
func (c *Catalog) Match(text string) []Skill {
	words := strings.Fields(text)
	for i, w := range words {
		w = strings.TrimLeft(w, `("'`)
		words[i] = strings.TrimRight(w, `.,;:!?)"'`)
	}

	var found []Skill
	seen := make(map[SkillID]bool)
	for i := 0; i < len(words); {
		id, n := c.matchAt(words[i:])
		if n == 0 {
			i++
			continue
		}
		if !seen[id] {
			seen[id] = true
			found = append(found, c.byID[id])
		}
		i += n
	}
	return found
}

// matchAt returns the skill named by the longest phrase that starts the
// given words, and how many words it spans. It returns zero words when no
// phrase matches.
func (c *Catalog) matchAt(words []string) (SkillID, int) {
	for n := min(maxPhraseWords, len(words)); n > 0; n-- {
		phrase := strings.Join(words[:n], " ")
		if id, ok := c.exact[phrase]; ok {
			return id, n
		}
		lower := strings.ToLower(phrase)
		if id, ok := c.phrases[lower]; ok && !unmatched[lower] {
			return id, n
		}
	}
	return "", 0
}
