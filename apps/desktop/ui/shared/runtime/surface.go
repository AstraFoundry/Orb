package runtime

import (
	"errors"
	"slices"
	"strings"
	"time"

	"orb.local/core/domain"
	"orb.local/core/goal"
	"orb.local/core/surface"
)

// SurfaceTarget names a Goal or a Post, as orbd's /surface routes do.
type SurfaceTarget struct {
	Kind surface.Kind `json:"kind"`
	ID   string       `json:"id"`
}

// PostTarget names a post.
func PostTarget(id string) SurfaceTarget { return SurfaceTarget{Kind: surface.Post, ID: id} }

// GoalTarget names a goal.
func GoalTarget(id domain.GoalID) SurfaceTarget {
	return SurfaceTarget{Kind: surface.Goal, ID: string(id)}
}

// SurfaceSummary is one row of GET /surface/posts or /surface/goals.
type SurfaceSummary struct {
	SurfaceTarget
	Headline  string            `json:"headline"`
	TopicKey  string            `json:"topicKey,omitempty"`
	GoalID    domain.GoalID     `json:"goalId,omitempty"`
	PostKind  domain.PostKind   `json:"postKind,omitempty"`
	Rank      domain.FeedRank   `json:"rank,omitempty"`
	Status    domain.GoalStatus `json:"status,omitempty"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

// SurfaceDetail is GET /surface/{posts|goals}/{id}: the LiteXML document
// with its comments, answers and runtime state.
type SurfaceDetail struct {
	Board   *goal.Board   `json:"board,omitempty"`
	Results []goal.Result `json:"results,omitempty"`
	SurfaceSummary
	Document surface.Document     `json:"document"`
	Comments surface.CommentState `json:"comments"`
	Answers  surface.Answers      `json:"answers"`
	Sessions *GoalSessionsState   `json:"sessions,omitempty"`
	Tasks    *GoalTasksState      `json:"tasks,omitempty"`
	Worktree *GoalWorktreeState   `json:"worktree,omitempty"`
	Delivery *PostDeliveryState   `json:"delivery,omitempty"`
}

// GoalSessionsState lists the sessions and triggers working toward a goal.
type GoalSessionsState struct {
	SessionIDs []domain.SessionID `json:"sessionIds"`
	TriggerIDs []domain.TriggerID `json:"triggerIds,omitempty"`
}

// GoalTasksState is a goal's plan as Orb's superagent keeps it: the branch
// tasks it split the work into and the user's requests it folded in.
type GoalTasksState struct {
	Tasks    []domain.GoalTask    `json:"tasks"`
	Requests []domain.GoalRequest `json:"requests,omitempty"`
}

// GoalWorktreeState is the git worktree a goal's agents share.
type GoalWorktreeState struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// PostDeliveryState is how a post was delivered to the user.
type PostDeliveryState struct {
	Pinned    bool      `json:"pinned"`
	Muted     bool      `json:"muted"`
	SpokenAt  time.Time `json:"spokenAt,omitzero"`
	DeletedAt time.Time `json:"deletedAt,omitzero"`
}

// ErrNotDelivered reports a comment or answer orbd saved but could not hand
// to Orb.
var ErrNotDelivered = errors.New("saved, but not delivered")

// SurfaceProvider reaches Orb's goals and posts: orbd over local HTTP when
// connected, or an in-memory fixture in previews. Its methods block and are
// safe from any goroutine.
type SurfaceProvider interface {
	ListPosts() ([]SurfaceSummary, error)
	ListGoals() ([]SurfaceSummary, error)
	// ListArchived returns only the posts or goals the user archived.
	ListArchived(kind surface.Kind) ([]SurfaceSummary, error)
	GetDetail(kind surface.Kind, id string) (SurfaceDetail, error)
	PostComment(kind surface.Kind, id, text, parentID, blockID, quote string) error
	PostAnswer(kind surface.Kind, id, askID, value string) error
	// AskReview asks Orb to have the post or goal reviewed against its
	// evidence, threaded under parentID when set; Orb picks the reviewer.
	AskReview(kind surface.Kind, id, parentID, text string) error
	// SetDelivery pins or mutes a post.
	SetDelivery(id string, pinned, muted bool) error
	// SetDeleted soft-deletes a post or goal, or restores it when deleted is false.
	SetDeleted(kind surface.Kind, id string, deleted bool) error
	// SetArchived archives a post or goal, or unarchives it when archived
	// is false. An archived post leaves the feed; an archived goal leaves the
	// goals and takes no new work.
	SetArchived(kind surface.Kind, id string, archived bool) error
	// Watch calls fn, from any goroutine, whenever a surface changes, until
	// stop is called.
	Watch(fn func(SurfaceTarget)) (stop func())
}

// Projects is GET /surface/projects (ADR 023): the projects Orb files goals
// into, how each goal is filed, and the tags in use.
type Projects struct {
	Projects []ProjectInfo                `json:"projects"`
	Goals    map[domain.GoalID]GoalFiling `json:"goals"`
	Tags     []string                     `json:"tags"`
}

// ProjectInfo is a project as the window shows it. Icon is a data URL of
// the image Orb found for it, empty when none.
type ProjectInfo struct {
	ID   domain.ProjectID `json:"id"`
	Name string           `json:"name"`
	Icon string           `json:"icon,omitempty"`
	// Glyph and Color mark a project no image marks (ADR 024).
	Glyph   string                 `json:"glyph,omitempty"`
	Color   string                 `json:"color,omitempty"`
	Sources []domain.ProjectSource `json:"sources,omitempty"`
}

// GoalFiling is the project and tags of one goal.
type GoalFiling struct {
	Project domain.ProjectID `json:"project,omitempty"`
	Tags    []string         `json:"tags,omitempty"`
}

// ProjectSource is a provider that also lists projects. An orbd without
// projects, or a test fake, need not be one.
type ProjectSource interface {
	ListProjects() (Projects, error)
}

// Project returns a project by ID.
func (p Projects) Project(id domain.ProjectID) (ProjectInfo, bool) {
	for _, x := range p.Projects {
		if x.ID == id {
			return x, true
		}
	}
	return ProjectInfo{}, false
}

// SurfaceSnapshot is the latest goals and posts with their details.
type SurfaceSnapshot struct {
	// Projects are the projects and filings, when the provider has them.
	Projects Projects
	Posts    []SurfaceSummary
	Goals    []SurfaceSummary
	// Archived are the posts and goals the user archived, most recent
	// first; an archived goal is in Goals too, with its detail.
	Archived []SurfaceSummary
	Details  map[SurfaceTarget]SurfaceDetail
}

// LoadSurfaces supports legacy and fixture providers. Live boards, actions
// and editorial pages each load through their own provider.
func LoadSurfaces(p SurfaceProvider) (SurfaceSnapshot, error) {
	snap := SurfaceSnapshot{Details: map[SurfaceTarget]SurfaceDetail{}}
	posts, err := p.ListPosts()
	if err != nil {
		return snap, err
	}
	goals, err := p.ListGoals()
	if err != nil {
		return snap, err
	}
	snap.Posts, snap.Goals = posts, goals
	for _, kind := range []surface.Kind{surface.Post, surface.Goal} {
		archived, err := p.ListArchived(kind)
		if err != nil {
			return snap, err
		}
		snap.Archived = append(snap.Archived, archived...)
	}
	slices.SortStableFunc(snap.Archived, func(a, b SurfaceSummary) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	load := func(t SurfaceTarget) {
		if d, err := p.GetDetail(t.Kind, t.ID); err == nil {
			snap.Details[t] = d
			// The detail folds comment activity and comment rank in.
			for i := range snap.Posts {
				if snap.Posts[i].SurfaceTarget == t {
					snap.Posts[i] = d.SurfaceSummary
				}
			}
		}
	}
	for _, g := range goals {
		load(g.SurfaceTarget)
	}
	if ps, ok := p.(ProjectSource); ok {
		// Projects only enrich the goals; without them goals stay unfiled.
		if projects, err := ps.ListProjects(); err == nil {
			snap.Projects = projects
		}
	}
	for _, post := range posts {
		load(post.SurfaceTarget)
	}
	return snap, nil
}

// SyncSurfaces loads the surfaces on the calling goroutine and shows them:
// for previews and tests, whose provider answers at once.
func (s *Store) SyncSurfaces() error {
	if s.Surfaces == nil {
		return nil
	}
	snap, err := LoadSurfaces(s.Surfaces)
	if err != nil {
		return err
	}
	s.Surface = snap
	if p, ok := s.Surfaces.(ReaderProvider); ok {
		page, err := p.Stories("for-you", "")
		if err != nil {
			return err
		}
		s.Reader.Mode = "for-you"
		s.Reader.Page = page
	}
	return nil
}

// RefreshSurfaces reloads the surfaces in the background and redraws the
// windows on the main thread. Refreshes asked for while one runs coalesce
// into one more. A failed load keeps what is shown.
func (s *Store) RefreshSurfaces() {
	if _, ok := s.Surfaces.(ActionProvider); ok {
		s.Dispatch(func() { s.RefreshGoals(); s.RefreshActions() })
		return
	}
	p := s.Surfaces
	if p == nil {
		return
	}
	s.surfaceMu.Lock()
	if s.loading {
		s.reload = true
		s.surfaceMu.Unlock()
		return
	}
	s.loading = true
	s.surfaceMu.Unlock()
	go func() {
		for {
			snap, err := LoadSurfaces(p)
			if err == nil {
				s.Dispatch(func() {
					s.Surface = snap
					s.invalidate()
					if s.OnSurfaces != nil {
						s.OnSurfaces()
					}
				})
			}
			s.surfaceMu.Lock()
			again := s.reload
			s.reload, s.loading = false, again
			s.surfaceMu.Unlock()
			if !again {
				return
			}
		}
	}()
}

// Detail returns the loaded detail of a goal or post.
func (s *Store) Detail(t SurfaceTarget) (SurfaceDetail, bool) {
	d, ok := s.Surface.Details[t]
	if !ok && t.Kind == surface.Post {
		if old := s.Actions.Selected; old != nil && old.SurfaceTarget == t {
			return *old, true
		}
		for _, pending := range s.Actions.Pending {
			if pending.SurfaceTarget == t {
				return pending, true
			}
		}
	}
	return d, ok
}

// SurfaceTheme is the appearance and language the embedded feed shell
// mirrors: the native tokens as CSS custom properties.
type SurfaceTheme struct {
	Dark   bool              `json:"dark"`
	Lang   string            `json:"lang"`
	Colors map[string]string `json:"colors"`
}

// ReportSurfaceTheme records the window's appearance and language, building
// the colors only when either changed, and tells OnSurfaceTheme.
func (s *Store) ReportSurfaceTheme(dark bool, lang string, colors func() map[string]string) {
	s.surfaceMu.Lock()
	if s.theme.Colors != nil && s.theme.Dark == dark && s.theme.Lang == lang {
		s.surfaceMu.Unlock()
		return
	}
	s.theme = SurfaceTheme{Dark: dark, Lang: lang, Colors: colors()}
	th, hook := s.theme, s.OnSurfaceTheme
	s.surfaceMu.Unlock()
	if hook != nil {
		hook(th)
	}
}

// SurfaceThemeNow returns the last reported appearance; safe from any goroutine.
func (s *Store) SurfaceThemeNow() SurfaceTheme {
	s.surfaceMu.Lock()
	defer s.surfaceMu.Unlock()
	return s.theme
}

// FocusSurface asks the feed to show a goal or post and tells OnSurfaceFocus,
// even when it is already focused: the shell may have moved since.
func (s *Store) FocusSurface(t SurfaceTarget) {
	s.surfaceMu.Lock()
	s.focus = t
	hook := s.OnSurfaceFocus
	s.surfaceMu.Unlock()
	if hook != nil {
		hook(t)
	}
}

// SurfaceFocus returns the goal or post last focused; safe from any goroutine.
func (s *Store) SurfaceFocus() SurfaceTarget {
	s.surfaceMu.Lock()
	defer s.surfaceMu.Unlock()
	return s.focus
}

// Root returns the first root block with tag.
func (d SurfaceDetail) Root(tag string) (surface.Block, bool) {
	for _, b := range d.Document.Blocks {
		if b.Tag == tag {
			return b, true
		}
	}
	return surface.Block{}, false
}

// Why is the post's one line on why it matters.
func (d SurfaceDetail) Why() string {
	if b, ok := d.Root("why"); ok {
		return Collapse(b.PlainText())
	}
	return ""
}

// Takeaways are the post's takeaway lines.
func (d SurfaceDetail) Takeaways() []string {
	b, ok := d.Root("takeaways")
	if !ok {
		return nil
	}
	var out []string
	for _, li := range b.Children {
		if text := Collapse(li.PlainText()); text != "" {
			out = append(out, text)
		}
	}
	return out
}

// CommentCount counts comments across threads.
func (d SurfaceDetail) CommentCount() int {
	n := 0
	for _, t := range d.Comments.Threads {
		n += len(t.Comments)
	}
	return n
}

// Agents are the agents that commented, in order of first comment.
func (d SurfaceDetail) Agents() []domain.AgentID {
	var out []domain.AgentID
	for _, t := range d.Comments.Threads {
		for _, c := range t.Comments {
			if c.AgentID != "" && !slices.Contains(out, c.AgentID) {
				out = append(out, c.AgentID)
			}
		}
	}
	return out
}

// Collapse joins whitespace runs into single spaces.
func Collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// RankOrder sorts blocking before speak before quiet; unranked is quiet.
func RankOrder(r domain.FeedRank) int {
	switch r {
	case domain.FeedBlocking:
		return 0
	case domain.FeedSpeak:
		return 1
	}
	return 2
}

// PrioritizedPosts returns the posts blocking first, then worth a look, then
// quiet; pinned first within a rank, then most recent.
func (s *Store) PrioritizedPosts() []SurfaceSummary {
	posts := slices.Clone(s.Surface.Posts)
	if _, live := s.Surfaces.(ActionProvider); live {
		posts = slices.Clone(s.Actions.Legacy)
	}
	pinned := func(p SurfaceSummary) bool {
		d, ok := s.Surface.Details[p.SurfaceTarget]
		return ok && d.Delivery != nil && d.Delivery.Pinned
	}
	slices.SortStableFunc(posts, func(a, b SurfaceSummary) int {
		if ra, rb := RankOrder(a.Rank), RankOrder(b.Rank); ra != rb {
			return ra - rb
		}
		if pa, pb := pinned(a), pinned(b); pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return posts
}
