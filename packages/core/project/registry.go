// Package project keeps the project registry: the projects Orb files goals
// into, which project and tags each goal carries, and the controlled tag
// vocabulary. A project is a thing the user cares about, not a repository;
// a repository is one kind of source. The registry is plain data with rules
// on it; adapters persist it and resolve sources on disk (ADR 023).
package project

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"orb.local/core/domain"
)

const (
	// MaxTags is how many tags may be in use at once. Past it, a new tag is
	// refused and the caller is told to reuse one.
	MaxTags = 20
	// MaxGoalTags is how many tags one goal carries.
	MaxGoalTags  = 4
	maxNameRunes = 60
	maxTagRunes  = 32
)

// ErrInvalid reports a name or tag the registry cannot take.
var ErrInvalid = errors.New("invalid project filing")

// Filing is how one goal is filed.
type Filing struct {
	Project domain.ProjectID `json:"project,omitempty"`
	Tags    []string         `json:"tags,omitempty"`
	// Manual is set when the superagent or the user chose the project; a
	// source seen later never moves a manually filed goal.
	Manual bool `json:"manual,omitempty"`
	// Folder is the folder the goal's work runs in (a repository's main
	// working tree), as its sessions report it. The superagent sees it for
	// a goal not yet filed, to look in and decide the project.
	Folder string `json:"folder,omitempty"`
}

// TagDef is a tag in the vocabulary and the other spellings that mean it.
type TagDef struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
}

// Registry is every project, every goal's filing and the tag vocabulary.
type Registry struct {
	Projects []domain.Project         `json:"projects"`
	Goals    map[domain.GoalID]Filing `json:"goals"`
	Tags     []TagDef                 `json:"tags"`
}

// New returns an empty registry.
func New() Registry {
	return Registry{Projects: []domain.Project{}, Goals: map[domain.GoalID]Filing{}, Tags: []TagDef{}}
}

// Normalize fills nil collections after decoding.
func (r *Registry) Normalize() {
	if r.Projects == nil {
		r.Projects = []domain.Project{}
	}
	if r.Goals == nil {
		r.Goals = map[domain.GoalID]Filing{}
	}
	if r.Tags == nil {
		r.Tags = []TagDef{}
	}
}

// Fold is the comparison key of a name: trimmed, inner whitespace
// collapsed, case folded.
func Fold(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// CleanName trims a project name and checks it.
func CleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", fmt.Errorf("%w: a project needs a name", ErrInvalid)
	}
	if r := []rune(name); len(r) > maxNameRunes {
		name = string(r[:maxNameRunes])
	}
	return name, nil
}

// Project returns a project by ID.
func (r *Registry) Project(id domain.ProjectID) (domain.Project, bool) {
	for _, p := range r.Projects {
		if p.ID == id {
			return p, true
		}
	}
	return domain.Project{}, false
}

// ByName finds a project by its folded name.
func (r *Registry) ByName(name string) (domain.Project, bool) {
	key := Fold(name)
	for _, p := range r.Projects {
		if Fold(p.Name) == key {
			return p, true
		}
	}
	return domain.Project{}, false
}

// BySource finds the project a source belongs to.
func (r *Registry) BySource(src domain.ProjectSource) (domain.Project, bool) {
	for _, p := range r.Projects {
		if slices.Contains(p.Sources, src) {
			return p, true
		}
	}
	return domain.Project{}, false
}

func projectID(name string, now time.Time) domain.ProjectID {
	sum := sha256.Sum256([]byte(Fold(name) + "\x00" + now.UTC().Format(time.RFC3339Nano)))
	return domain.ProjectID("p" + hex.EncodeToString(sum[:8]))
}

// Ensure returns the project named name, creating it when none has that
// name. A non-empty icon is kept when the project has none yet.
func (r *Registry) Ensure(name, icon string, now time.Time) (domain.Project, error) {
	clean, err := CleanName(name)
	if err != nil {
		return domain.Project{}, err
	}
	if p, ok := r.ByName(clean); ok {
		if icon != "" && p.Icon == "" {
			p = r.update(p.ID, func(p *domain.Project) { p.Icon = icon; p.UpdatedAt = now })
		}
		return p, nil
	}
	p := domain.Project{ID: projectID(clean, now), Name: clean, Icon: icon, CreatedAt: now, UpdatedAt: now}
	r.Projects = append(r.Projects, p)
	return p, nil
}

// EnsureSource returns the project src belongs to. With none, it takes the
// project named name (creating it) and adds src to it.
func (r *Registry) EnsureSource(src domain.ProjectSource, name, icon string, now time.Time) (domain.Project, error) {
	if src.Ref == "" {
		return domain.Project{}, fmt.Errorf("%w: a source needs a reference", ErrInvalid)
	}
	if p, ok := r.BySource(src); ok {
		if icon != "" && p.Icon == "" {
			p = r.update(p.ID, func(p *domain.Project) { p.Icon = icon; p.UpdatedAt = now })
		}
		return p, nil
	}
	p, err := r.Ensure(name, icon, now)
	if err != nil {
		return domain.Project{}, err
	}
	return r.update(p.ID, func(p *domain.Project) {
		p.Sources = append(p.Sources, src)
		p.UpdatedAt = now
	}), nil
}

func (r *Registry) update(id domain.ProjectID, fn func(*domain.Project)) domain.Project {
	for i := range r.Projects {
		if r.Projects[i].ID == id {
			fn(&r.Projects[i])
			return r.Projects[i]
		}
	}
	return domain.Project{}
}

// SetIcon sets the image file that marks a project.
func (r *Registry) SetIcon(id domain.ProjectID, icon string, now time.Time) bool {
	p := r.update(id, func(p *domain.Project) { p.Icon = icon; p.UpdatedAt = now })
	return p.ID != ""
}

// SetGlyph marks a project with a library icon and a color.
func (r *Registry) SetGlyph(id domain.ProjectID, glyph, color string, now time.Time) error {
	glyph, color = strings.TrimSpace(glyph), strings.ToUpper(strings.TrimSpace(color))
	if !slices.Contains(Glyphs, glyph) {
		return fmt.Errorf("%w: pick a glyph from %s", ErrInvalid, strings.Join(Glyphs, ", "))
	}
	if !hexColor.MatchString(color) {
		return fmt.Errorf("%w: give the color as #RRGGBB", ErrInvalid)
	}
	if p := r.update(id, func(p *domain.Project) { p.Glyph, p.Color, p.UpdatedAt = glyph, color, now }); p.ID == "" {
		return fmt.Errorf("%w: no such project", ErrInvalid)
	}
	return nil
}

var hexColor = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// AddSource adds a place the project's work happens. A source belongs to
// one project; adding it to another is refused with that project's name.
func (r *Registry) AddSource(id domain.ProjectID, src domain.ProjectSource, now time.Time) error {
	if src.Ref == "" || src.Kind == "" {
		return fmt.Errorf("%w: a source needs a kind and a reference", ErrInvalid)
	}
	if other, ok := r.BySource(src); ok {
		if other.ID == id {
			return nil
		}
		return fmt.Errorf("%w: %s already belongs to the project %q", ErrInvalid, src.Ref, other.Name)
	}
	if p := r.update(id, func(p *domain.Project) { p.Sources = append(p.Sources, src); p.UpdatedAt = now }); p.ID == "" {
		return fmt.Errorf("%w: no such project", ErrInvalid)
	}
	return nil
}

// SeeFolder records the folder a goal's work runs in. When a project
// already counts that folder among its sources, a goal not filed by hand
// goes there: the superagent filed that folder once, and its later goals
// follow. It reports whether the goal's filing changed.
func (r *Registry) SeeFolder(goal domain.GoalID, folder string) bool {
	if goal == "" || folder == "" {
		return false
	}
	f := r.Goals[goal]
	changed := f.Folder != folder
	f.Folder = folder
	r.Goals[goal] = f
	for _, kind := range []domain.ProjectSourceKind{domain.SourceRepo, domain.SourceFolder} {
		if p, ok := r.BySource(domain.ProjectSource{Kind: kind, Ref: folder}); ok {
			if r.File(goal, p.ID, false) {
				changed = true
			}
			break
		}
	}
	return changed
}

// Unfiled lists the goals with a known folder and no project.
func (r *Registry) Unfiled() map[domain.GoalID]string {
	out := map[domain.GoalID]string{}
	for id, f := range r.Goals {
		if f.Project == "" && f.Folder != "" {
			out[id] = f.Folder
		}
	}
	return out
}

// Filing returns how a goal is filed.
func (r *Registry) Filing(goal domain.GoalID) (Filing, bool) {
	f, ok := r.Goals[goal]
	return f, ok
}

// File puts a goal in a project. manual marks a choice the superagent or
// the user made; an automatic filing never replaces a manual one.
func (r *Registry) File(goal domain.GoalID, project domain.ProjectID, manual bool) bool {
	if goal == "" || project == "" {
		return false
	}
	if _, ok := r.Project(project); !ok {
		return false
	}
	f := r.Goals[goal]
	if f.Manual && !manual {
		return false
	}
	if f.Project == project && (f.Manual || !manual) {
		return false
	}
	f.Project, f.Manual = project, f.Manual || manual
	r.Goals[goal] = f
	return true
}

// Forget drops a goal's filing, as when the goal is deleted or merged away.
func (r *Registry) Forget(goal domain.GoalID) { delete(r.Goals, goal) }

// Prune removes projects no goal is filed in and that have no source, and
// tags no goal uses. A project with a source stays: the source keeps
// filing new goals into it.
func (r *Registry) Prune() {
	used := map[domain.ProjectID]bool{}
	tags := map[string]bool{}
	for _, f := range r.Goals {
		used[f.Project] = true
		for _, t := range f.Tags {
			tags[t] = true
		}
	}
	r.Projects = slices.DeleteFunc(r.Projects, func(p domain.Project) bool { return !used[p.ID] && len(p.Sources) == 0 })
	r.Tags = slices.DeleteFunc(r.Tags, func(t TagDef) bool { return !tags[t.Name] })
}

// NormalizeTag turns raw into a tag: lower case, words joined by "-", with
// at most one "key:" prefix ("area:voice"). Letters of any script, digits,
// "-" and "_" are kept; anything else separates words.
func NormalizeTag(raw string) (string, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	raw = strings.TrimPrefix(raw, "#")
	key, value, hasKey := strings.Cut(raw, ":")
	part := func(s string) string {
		var b strings.Builder
		dash := false
		for _, c := range s {
			switch {
			case unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_':
				if dash && b.Len() > 0 {
					b.WriteByte('-')
				}
				dash = false
				b.WriteRune(c)
			default:
				dash = true
			}
		}
		return b.String()
	}
	tag := part(raw)
	if hasKey {
		k, v := part(key), part(value)
		if k == "" || v == "" {
			return "", fmt.Errorf("%w: write a tag as key:value or one word", ErrInvalid)
		}
		tag = k + ":" + v
	}
	if tag == "" {
		return "", fmt.Errorf("%w: a tag needs a word", ErrInvalid)
	}
	if len([]rune(tag)) > maxTagRunes {
		return "", fmt.Errorf("%w: keep a tag under %d characters", ErrInvalid, maxTagRunes)
	}
	return tag, nil
}

// canonical returns the vocabulary tag a normalized tag means, if any.
func (r *Registry) canonical(tag string) (string, bool) {
	for _, d := range r.Tags {
		if d.Name == tag || slices.Contains(d.Aliases, tag) {
			return d.Name, true
		}
	}
	return "", false
}

// InUse lists the tags some goal carries, in vocabulary order.
func (r *Registry) InUse() []string {
	used := map[string]bool{}
	for _, f := range r.Goals {
		for _, t := range f.Tags {
			used[t] = true
		}
	}
	var out []string
	for _, d := range r.Tags {
		if used[d.Name] {
			out = append(out, d.Name)
		}
	}
	return out
}

// Tag sets a goal's tags. Each is normalized and mapped to the vocabulary
// tag it means. A tag the vocabulary lacks joins it while fewer than
// MaxTags are in use; past that the call fails and names the tags to
// reuse. A goal keeps at most MaxGoalTags.
func (r *Registry) Tag(goal domain.GoalID, raws []string) ([]string, error) {
	if goal == "" {
		return nil, fmt.Errorf("%w: name the goal", ErrInvalid)
	}
	var tags []string
	var added []string
	for _, raw := range raws {
		tag, err := NormalizeTag(raw)
		if err != nil {
			return nil, err
		}
		if c, ok := r.canonical(tag); ok {
			tag = c
		} else if !slices.Contains(added, tag) {
			added = append(added, tag)
		}
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	if len(tags) > MaxGoalTags {
		return nil, fmt.Errorf("%w: give a goal at most %d tags", ErrInvalid, MaxGoalTags)
	}
	inUse := r.InUse()
	free := MaxTags - len(inUse)
	for _, t := range r.Goals[goal].Tags {
		// Tags only this goal uses free up when it drops them.
		if r.usedOnlyBy(t, goal) && !slices.Contains(tags, t) {
			free++
		}
	}
	fresh := 0
	for _, t := range added {
		if !slices.Contains(inUse, t) {
			fresh++
		}
	}
	if fresh > free {
		return nil, fmt.Errorf("%w: %d tags are in use already; reuse one of %s, or merge synonyms first", ErrInvalid, len(inUse), strings.Join(inUse, ", "))
	}
	for _, t := range added {
		if _, ok := r.canonical(t); !ok {
			r.Tags = append(r.Tags, TagDef{Name: t})
		}
	}
	f := r.Goals[goal]
	f.Tags = tags
	r.Goals[goal] = f
	return tags, nil
}

func (r *Registry) usedOnlyBy(tag string, goal domain.GoalID) bool {
	for id, f := range r.Goals {
		if id != goal && slices.Contains(f.Tags, tag) {
			return false
		}
	}
	return true
}

// MergeTag folds the tag from into into: every goal carrying from carries
// into instead, and from becomes an alias of into.
func (r *Registry) MergeTag(from, into string) error {
	f, err := NormalizeTag(from)
	if err != nil {
		return err
	}
	t, err := NormalizeTag(into)
	if err != nil {
		return err
	}
	if c, ok := r.canonical(t); ok {
		t = c
	}
	if f == t {
		return nil
	}
	var aliases []string
	r.Tags = slices.DeleteFunc(r.Tags, func(d TagDef) bool {
		if d.Name == f {
			aliases = append(aliases, d.Aliases...)
			return true
		}
		return false
	})
	found := false
	for i := range r.Tags {
		if r.Tags[i].Name == t {
			r.Tags[i].Aliases = append(r.Tags[i].Aliases, append([]string{f}, aliases...)...)
			found = true
		}
	}
	if !found {
		r.Tags = append(r.Tags, TagDef{Name: t, Aliases: append([]string{f}, aliases...)})
	}
	for id, g := range r.Goals {
		if !slices.Contains(g.Tags, f) {
			continue
		}
		next := make([]string, 0, len(g.Tags))
		for _, x := range g.Tags {
			if x == f {
				x = t
			}
			if !slices.Contains(next, x) {
				next = append(next, x)
			}
		}
		g.Tags = next
		r.Goals[id] = g
	}
	return nil
}

// Apply fills a goal's project and tags from the registry.
func (r *Registry) Apply(g *domain.Goal) {
	f, ok := r.Goals[g.ID]
	if !ok {
		return
	}
	if p, ok := r.Project(f.Project); ok {
		g.ProjectID, g.Project = p.ID, p.Name
	}
	g.Tags = slices.Clone(f.Tags)
}
