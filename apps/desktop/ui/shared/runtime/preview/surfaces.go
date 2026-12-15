package preview

import (
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/editorial"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/runtime"
)

// Surfaces is the preview's goals and feed posts, held in memory: comments,
// answers and review requests change them as orbd would.
type Surfaces struct {
	profile editorial.Profile
	stories []editorial.Story
	orb     *Orb
	mu      sync.Mutex
	entries map[runtime.SurfaceTarget]*entry
	subs    map[int]func(runtime.SurfaceTarget)
	next    int
}

type entry struct {
	summary   runtime.SurfaceSummary
	doc       surface.Document
	comments  surface.CommentState
	answers   surface.Answers
	sessions  *runtime.GoalSessionsState
	tasks     *runtime.GoalTasksState
	worktree  *runtime.GoalWorktreeState
	delivery  *runtime.PostDeliveryState
	deletedAt time.Time
	// archived takes a post off the feed and shows a goal as archived.
	archived bool
}

var (
	_ runtime.SurfaceProvider = (*Surfaces)(nil)
	_ runtime.ProjectSource   = (*Surfaces)(nil)
)

// ListProjects files the preview's goals: Orb's and Arion's goals in their
// products, the trip in a project with no repository (ADR 023).
func (s *Surfaces) ListProjects() (runtime.Projects, error) {
	mark := func(fill string) string {
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(
			`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="8" fill="`+fill+
				`"/><circle cx="16" cy="16" r="7" fill="#fff" fill-opacity=".9"/></svg>`))
	}
	zh := s.orb.Snapshot().Settings.Language == application.SimplifiedChinese
	trip := "Tokyo trip"
	if zh {
		trip = "东京行程"
	}
	return runtime.Projects{
		Projects: []runtime.ProjectInfo{
			{ID: "p-orb", Name: "Orb", Icon: mark("#14110F"), Sources: []domain.ProjectSource{{Kind: domain.SourceRepo, Ref: "~/code/orb"}}},
			{ID: "p-arion", Name: "Arion", Icon: mark("#335DDB"), Sources: []domain.ProjectSource{{Kind: domain.SourceRepo, Ref: "~/code/arion"}}},
			{ID: "p-trip", Name: trip, Glyph: "plane", Color: "#2F7D8C"},
		},
		Goals: map[domain.GoalID]runtime.GoalFiling{
			"g-upload-race":  {Project: "p-orb", Tags: []string{"area:reliability"}},
			"g-dark-mode":    {Project: "p-arion", Tags: []string{"area:ui"}},
			"g-trip-flights": {Project: "p-trip", Tags: []string{"travel"}},
		},
		Tags: []string{"area:reliability", "area:ui", "travel"},
	}, nil
}

// Surfaces returns the preview's goals and posts.
func (o *Orb) Surfaces() *Surfaces { return o.surfaces }

func newSurfaces(o *Orb, zh bool, now time.Time) *Surfaces {
	s := &Surfaces{orb: o, entries: map[runtime.SurfaceTarget]*entry{}, subs: map[int]func(runtime.SurfaceTarget){}}
	s.seedReader(zh, now)
	pick := func(en, cn string) string {
		if zh {
			return cn
		}
		return en
	}
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	// Orb opened each goal, folded the user's requests in and split the
	// work into branches; the agents behind them stay out of sight.
	s.add(pick(goalUploadEN, goalUploadZH), ago(40*time.Second), func(e *entry) {
		const g = "g-upload-race"
		// The branch that waits asks in the goal's comments (ADR 014).
		e.comment(domain.FeedComment{AgentID: "codex", Role: domain.CommentExecutor, CreatedAt: ago(40 * time.Second),
			Text: pick("The guard is in. To confirm it, I'd run the upload tests fifty times. This only reads and runs tests in the worktree.",
				"保护已经加上。为了确认，我想把上传测试连跑五十次。这只会在工作区里读文件、跑测试。"),
			EvidenceRefs: []domain.EvidenceRef{{SessionID: "s-codex", EntryStart: 6, EntryEnd: 6}},
			Ask: &domain.CommentAsk{ID: "perm-upload-tests", Detail: "go test ./upload/... -run Retry -count=50", Recommended: "allow-once",
				Options: []domain.CommentReply{
					{Value: "allow-once", Label: pick("Allow once", "允许一次"), Kind: "allow-once"},
					{Value: "allow-always", Label: pick("Always for this goal", "此目标内都允许"), Kind: "allow-always"},
					{Value: "reject", Label: pick("Don't", "不要"), Kind: "reject"},
				}}}, surface.AddCommentOptions{})
		e.sessions = &runtime.GoalSessionsState{SessionIDs: []domain.SessionID{"s-codex"}}
		e.worktree = &runtime.GoalWorktreeState{Path: "~/code/orb/.worktrees/upload-race-a1b2", Branch: "orb/upload-race-a1b2"}
		e.tasks = &runtime.GoalTasksState{
			Tasks: []domain.GoalTask{
				{ID: "t-repro", GoalID: g, Title: pick("Reproduce the failure", "复现失败"), Status: domain.GoalTaskDone,
					Outcome: pick("Fails 11 of 200 runs locally with -count=200.", "本地用 -count=200 跑 200 次，失败 11 次。"),
					AgentID: "codex", SessionID: "s-codex", CreatedAt: ago(6 * time.Minute), UpdatedAt: ago(5 * time.Minute)},
				{ID: "t-fix", GoalID: g, DependsOn: []domain.GoalTaskID{"t-repro"}, Title: pick("Guard the double close in the retry loop", "修复重试循环里的重复关闭"), Status: domain.GoalTaskNeedsYou,
					Activity: pick("Wants to run the upload tests", "想运行上传测试"),
					AgentID:  "codex", SessionID: "s-codex", Branch: "orb/upload-race-a1b2", Attempt: 2,
					CreatedAt: ago(5 * time.Minute), UpdatedAt: ago(40 * time.Second)},
				{ID: "t-regress", GoalID: g, ParentID: "t-fix", Title: pick("Add a regression test for the double close", "为重复关闭加回归测试"),
					Status: domain.GoalTaskQueued, DependsOn: []domain.GoalTaskID{"t-fix"},
					CreatedAt: ago(2 * time.Minute), UpdatedAt: ago(2 * time.Minute)},
				{ID: "t-review", GoalID: g, Title: pick("Review the fix", "评审修复"), Status: domain.GoalTaskDone,
					Outcome: pick("The guard is right; errgroup would work too, but this is the smaller change.", "这个保护是对的；errgroup 也行，但这个改动更小。"),
					AgentID: "cursor", SessionID: "s-cursor", DependsOn: []domain.GoalTaskID{"t-repro"},
					CreatedAt: ago(3 * time.Minute), UpdatedAt: ago(80 * time.Second)},
			},
			Requests: []domain.GoalRequest{
				{Text: pick("The upload test fails about one run in five on CI. Find out why and fix it.", "上传测试在 CI 上大概五次失败一次。找出原因并修好。"), At: ago(6 * time.Minute)},
				{Text: pick("Can we also add a regression test for the double close?", "能不能顺便加一个重复关闭的回归测试？"), At: ago(2 * time.Minute)},
			},
		}
	})
	s.add(pick(goalDarkEN, goalDarkZH), ago(5*time.Second), func(e *entry) {
		const g = "g-dark-mode"
		e.sessions = &runtime.GoalSessionsState{SessionIDs: []domain.SessionID{"s-claude"}}
		e.worktree = &runtime.GoalWorktreeState{Path: "~/code/arion", Branch: "arion/dark-mode"}
		e.tasks = &runtime.GoalTasksState{
			Tasks: []domain.GoalTask{
				{ID: "t-tokens", GoalID: g, Title: pick("Map the settings colors to Sunbeam tokens", "把设置页颜色换成 Sunbeam token"), Status: domain.GoalTaskDone,
					Outcome: pick("No new colors; every view reads semantic tokens.", "没有新颜色，所有视图都读语义 token。"),
					AgentID: "claude", SessionID: "s-claude", CreatedAt: ago(3 * time.Minute), UpdatedAt: ago(2 * time.Minute)},
				{ID: "t-switch", GoalID: g, DependsOn: []domain.GoalTaskID{"t-tokens"}, Title: pick("Add the appearance switch", "加上外观开关"), Status: domain.GoalTaskRunning,
					Activity: pick("Editing ui/pages/settings/general.go", "正在编辑 ui/pages/settings/general.go"),
					AgentID:  "claude", SessionID: "s-claude", Branch: "arion/dark-mode",
					CreatedAt: ago(2 * time.Minute), UpdatedAt: ago(5 * time.Second)},
				{ID: "t-shots", GoalID: g, Title: pick("Check light and dark snapshots", "检查浅色和深色截图"), Status: domain.GoalTaskQueued,
					DependsOn: []domain.GoalTaskID{"t-switch"}, CreatedAt: ago(2 * time.Minute), UpdatedAt: ago(2 * time.Minute)},
			},
			Requests: []domain.GoalRequest{
				{Text: pick("Add a dark mode switch to the settings window, following Sunbeam.", "在设置窗口加一个深色模式开关，遵循 Sunbeam。"), At: ago(3 * time.Minute)},
			},
		}
	})

	// A goal outside any repository, in a project of its own (ADR 023).
	s.add(pick(goalTripEN, goalTripZH), ago(4*time.Minute), func(e *entry) {
		const g = "g-trip-flights"
		e.comment(domain.FeedComment{Role: domain.CommentExecutor, CreatedAt: ago(4 * time.Minute),
			Text: pick("Two flights fit. The morning one is ¥380 cheaper but lands at 06:10; the evening one lands at 18:40.",
				"有两个航班合适。早班便宜 380 元，但 06:10 落地；晚班 18:40 落地。"),
			Ask: &domain.CommentAsk{ID: "pick-flight", Recommended: "evening",
				Options: []domain.CommentReply{
					{Value: "evening", Label: pick("Evening flight", "晚班")},
					{Value: "morning", Label: pick("Morning flight", "早班")},
				}}}, surface.AddCommentOptions{})
		e.tasks = &runtime.GoalTasksState{
			Tasks: []domain.GoalTask{
				{ID: "t-search", GoalID: g, Title: pick("Compare flights", "比较航班"), Status: domain.GoalTaskNeedsYou,
					Activity: pick("Waiting for you to pick a flight", "等你选航班"), CreatedAt: ago(9 * time.Minute), UpdatedAt: ago(4 * time.Minute)},
			},
			Requests: []domain.GoalRequest{{Text: pick("Find flights to Tokyo for the 14th.", "找 14 号去东京的机票。"), At: ago(10 * time.Minute)}},
		}
	})

	s.add(pick(postUploadEN, postUploadZH), ago(3*time.Minute), func(e *entry) {
		e.delivery = &runtime.PostDeliveryState{Pinned: true}
		root := e.comment(domain.FeedComment{AgentID: "codex", Role: domain.CommentExecutor, CreatedAt: ago(3 * time.Minute),
			Text:         pick("Fixed on orb/upload-race-a1b2. I'd like to run the upload tests to confirm; they need your permission.", "已在 orb/upload-race-a1b2 上修好。想跑一下上传测试确认，需要你的许可。"),
			EvidenceRefs: []domain.EvidenceRef{{SessionID: "s-codex", EntryStart: 4, EntryEnd: 5, FilePaths: []string{"upload/retry.go"}}}}, surface.AddCommentOptions{})
		you := e.comment(domain.FeedComment{ParentID: root, Role: domain.CommentHuman, CreatedAt: ago(2 * time.Minute),
			Text: pick("Can we also add a regression test for the double close?", "能不能顺便加一个重复关闭的回归测试？")}, surface.AddCommentOptions{})
		e.comment(domain.FeedComment{ParentID: you, AgentID: "codex", Role: domain.CommentExecutor, CreatedAt: ago(100 * time.Second),
			Text: pick("Good call. I'll add TestRetryClosesOnce as soon as the suite runs.", "好主意。测试能跑之后，我就加上 TestRetryClosesOnce。")}, surface.AddCommentOptions{})
		e.comment(domain.FeedComment{AgentID: "cursor", Role: domain.CommentReviewer, CreatedAt: ago(80 * time.Second),
			Text:         pick("The guard is right. errgroup would work too, but this is the smaller change.", "这个保护是对的。errgroup 也行，但这个改动更小。"),
			EvidenceRefs: []domain.EvidenceRef{{SessionID: "s-cursor", EntryStart: 2, EntryEnd: 2}}},
			surface.AddCommentOptions{BlockID: "fix", Quote: "once.Do"})
		e.comment(domain.FeedComment{Role: domain.CommentWatcher, CreatedAt: ago(70 * time.Second),
			Text: pick("Before this change, CI failed 11 of the last 50 upload runs.", "改动之前，最近 50 次上传测试在 CI 上失败了 11 次。")}, surface.AddCommentOptions{})
	})
	s.add(pick(postReviewEN, postReviewZH), ago(12*time.Minute), func(e *entry) {
		e.comment(domain.FeedComment{AgentID: "cursor", Role: domain.CommentReviewer, CreatedAt: ago(12 * time.Minute),
			Text:         pick("The locale fix is one line in cacheKey(). The two nits can ride along.", "语言的修复只是 cacheKey() 里的一行。两处小问题可以一起改。"),
			EvidenceRefs: []domain.EvidenceRef{{SessionID: "s-cursor", EntryStart: 2, EntryEnd: 2, FilePaths: []string{"src/cache.ts", "src/feed.ts"}}}}, surface.AddCommentOptions{})
	})
	s.add(pick(postDarkEN, postDarkZH), ago(30*time.Second), func(e *entry) {
		e.comment(domain.FeedComment{AgentID: "claude", Role: domain.CommentExecutor, CreatedAt: ago(30 * time.Second),
			Text: pick("Sunbeam tokens only, no new colors. The switch follows the system until you flip it.", "只用 Sunbeam 的 token，不加新颜色。在你手动切换之前，开关跟随系统。")}, surface.AddCommentOptions{})
	})
	s.add(pick(postMyGoEN, postMyGoZH), ago(2*time.Hour), func(e *entry) {
		e.comment(domain.FeedComment{Role: domain.CommentWatcher, CreatedAt: ago(2 * time.Hour),
			Text: pick("From the releases page I watch for you. No breaking changes are listed.", "来自我替你关注的发布页。没有列出破坏性变更。")}, surface.AddCommentOptions{})
	})
	s.add(pick(postIdeaEN, postIdeaZH), ago(35*time.Minute), nil)
	s.add(pick(postPluginEN, postPluginZH), ago(25*time.Minute), nil)
	s.add(pick(postInheritEN, postInheritZH), ago(8*time.Minute), nil)
	return s
}

func (s *Surfaces) add(xml string, at time.Time, setup func(*entry)) {
	doc, err := surface.Parse([]byte(xml))
	if err != nil {
		panic(fmt.Sprintf("preview surface: %v", err))
	}
	if issues := surface.Validate(doc, surface.ValidateOptions{}); len(issues) != 0 {
		panic(fmt.Sprintf("preview surface %s: %v", doc.Attrs["id"], issues))
	}
	t := runtime.SurfaceTarget{Kind: doc.Kind, ID: doc.Attrs["id"]}
	e := &entry{doc: doc, comments: surface.CommentState{Threads: []surface.CommentThread{}}, answers: surface.Answers{}}
	e.summary = runtime.SurfaceSummary{SurfaceTarget: t, UpdatedAt: at, TopicKey: doc.Attrs["topic"],
		GoalID: domain.GoalID(doc.Attrs["goal"]), PostKind: domain.PostKind(doc.Attrs["kind"]),
		Rank: domain.FeedRank(doc.Attrs["rank"]), Status: domain.GoalStatus(doc.Attrs["status"])}
	if b, ok := firstBlock(doc, "headline"); ok {
		e.summary.Headline = runtime.Collapse(b.PlainText())
	}
	if setup != nil {
		setup(e)
	}
	s.entries[t] = e
}

// openGoal adds the goal Orb opens for a typed request, headlined by it.
func (s *Surfaces) openGoal(id domain.GoalID, headline, request string, at time.Time) {
	var h strings.Builder
	if err := xml.EscapeText(&h, []byte(headline)); err != nil {
		panic(fmt.Sprintf("preview goal: %v", err))
	}
	doc := fmt.Sprintf("<goal version=\"1\" id=\"%s\" status=\"active\">\n<headline>%s</headline>\n</goal>", id, h.String())
	s.mu.Lock()
	s.add(doc, at, func(e *entry) {
		e.tasks = &runtime.GoalTasksState{Tasks: []domain.GoalTask{}, Requests: []domain.GoalRequest{{Text: request, At: at}}}
	})
	subs := slices.Collect(maps.Values(s.subs))
	s.mu.Unlock()
	for _, fn := range subs {
		fn(runtime.GoalTarget(id))
	}
}

func firstBlock(doc surface.Document, tag string) (surface.Block, bool) {
	for _, b := range doc.Blocks {
		if b.Tag == tag {
			return b, true
		}
	}
	return surface.Block{}, false
}

// comment adds a fixture comment and returns its ID.
func (e *entry) comment(c domain.FeedComment, opts surface.AddCommentOptions) string {
	added, err := e.comments.AddComment(c, opts)
	if err != nil {
		panic(fmt.Sprintf("preview comment: %v", err))
	}
	return added.ID
}

// ListArchived returns only the posts or goals the user archived.
func (s *Surfaces) ListArchived(kind surface.Kind) ([]runtime.SurfaceSummary, error) {
	return s.listWhere(kind, func(e *entry) bool { return e.archived }), nil
}

func (s *Surfaces) list(kind surface.Kind) []runtime.SurfaceSummary {
	return s.listWhere(kind, func(e *entry) bool { return kind == surface.Goal || !e.archived })
}

func (s *Surfaces) listWhere(kind surface.Kind, keep func(*entry) bool) []runtime.SurfaceSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []runtime.SurfaceSummary
	for t, e := range s.entries {
		if !strings.HasPrefix(t.ID, "story-") && t.Kind == kind && e.deletedAt.IsZero() && keep(e) {
			out = append(out, e.detail().SurfaceSummary)
		}
	}
	slices.SortFunc(out, func(a, b runtime.SurfaceSummary) int {
		if a.UpdatedAt.Equal(b.UpdatedAt) {
			return strings.Compare(a.ID, b.ID)
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return out
}

// detail copies the entry as orbd serves it: comment activity and copies of
// the mutable state. Callers hold s.mu.
func (e *entry) detail() runtime.SurfaceDetail {
	d := runtime.SurfaceDetail{SurfaceSummary: e.summary, Document: e.doc, Answers: maps.Clone(e.answers),
		Sessions: e.sessions, Tasks: e.tasks, Worktree: e.worktree, Delivery: e.delivery}
	if e.archived && e.summary.Kind == surface.Goal {
		d.Status = domain.GoalArchived
	}
	d.Board = previewBoard(d)
	d.Comments = e.comments.ReadComments(0)
	for _, t := range d.Comments.Threads {
		for _, c := range t.Comments {
			if c.CreatedAt.After(d.UpdatedAt) {
				d.UpdatedAt = c.CreatedAt
			}
		}
	}
	return d
}

// ListPosts returns the posts, most recent first.
func (s *Surfaces) ListPosts() ([]runtime.SurfaceSummary, error) { return s.list(surface.Post), nil }

// ListGoals returns the goals, most recent first.
func (s *Surfaces) ListGoals() ([]runtime.SurfaceSummary, error) { return s.list(surface.Goal), nil }

// GetDetail returns a goal or post.
func (s *Surfaces) GetDetail(kind surface.Kind, id string) (runtime.SurfaceDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[runtime.SurfaceTarget{Kind: kind, ID: id}]
	if !ok {
		return runtime.SurfaceDetail{}, fmt.Errorf("surface %s %s not found", kind, id)
	}
	return e.detail(), nil
}

func (s *Surfaces) change(t runtime.SurfaceTarget, fn func(*entry) error) error {
	s.mu.Lock()
	e, ok := s.entries[t]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("surface %s %s not found", t.Kind, t.ID)
	}
	err := fn(e)
	subs := slices.Collect(maps.Values(s.subs))
	s.mu.Unlock()
	if err != nil {
		return err
	}
	for _, fn := range subs {
		fn(t)
	}
	return nil
}

// PostComment adds the user's comment, or an annotation of a block's quote.
func (s *Surfaces) PostComment(kind surface.Kind, id, text, parentID, blockID, quote string) error {
	t := runtime.SurfaceTarget{Kind: kind, ID: id}
	var comment string
	err := s.change(t, func(e *entry) error {
		if blockID != "" || quote != "" {
			b, ok := e.doc.Block(blockID)
			if !ok || !strings.Contains(b.PlainText(), quote) || parentID != "" {
				return fmt.Errorf("%w: use a current block and quote when starting an annotation", surface.ErrInvalid)
			}
		}
		c, err := e.comments.AddComment(domain.FeedComment{Role: domain.CommentHuman, Text: text, ParentID: parentID},
			surface.AddCommentOptions{BlockID: blockID, Quote: quote})
		comment = c.ID
		return err
	})
	if err == nil {
		if agent := mentioned(text); agent != "" {
			s.reply(t, comment, agent, domain.CommentExecutor,
				"On it. I'll post back here when it's done.",
				"收到，做完后在这里回复你。")
		}
	}
	return err
}

// PostAnswer submits the user's choice for an ask. A plugin's ask turns
// the plugin on, or leaves it a draft (ADR 031).
func (s *Surfaces) PostAnswer(kind surface.Kind, id, askID, value string) error {
	if plugin, ok := strings.CutPrefix(askID, "plugin-"); ok && s.orb != nil {
		defer s.orb.answerPlugin(domain.PluginID(plugin), value == "on")
	}
	return s.change(runtime.SurfaceTarget{Kind: kind, ID: id}, func(e *entry) error {
		// A decision in a comment (ADR 014) settles there.
		for i := range e.comments.Threads {
			for j := range e.comments.Threads[i].Comments {
				if ask := e.comments.Threads[i].Comments[j].Ask; ask != nil && ask.ID == askID {
					ask.Answered = value
					// Mirror the daemon's permission settlement in the seeded
					// session. Keep previously returned snapshots immutable.
					cm := e.comments.Threads[i].Comments[j]
					if e.tasks != nil && len(cm.EvidenceRefs) > 0 && cm.EvidenceRefs[0].SessionID != "" {
						state := *e.tasks
						state.Tasks = slices.Clone(state.Tasks)
						for k := range state.Tasks {
							task := &state.Tasks[k]
							if task.Status == domain.GoalTaskNeedsYou && task.SessionID == cm.EvidenceRefs[0].SessionID {
								task.Status = domain.GoalTaskRunning
								task.Activity = ""
								task.UpdatedAt = time.Now()
							}
						}
						e.tasks = &state
						e.summary.Status = domain.GoalStatusOf(state.Tasks)
					}
					return nil
				}
			}
		}
		_, err := e.answers.Save(e.doc, askID, value, surface.AnswerSubmitted, time.Now())
		return err
	})
}

// AskReview posts the user's request and, unless static, a reviewer's
// answer a moment later.
func (s *Surfaces) AskReview(kind surface.Kind, id, parentID, text string) error {
	t := runtime.SurfaceTarget{Kind: kind, ID: id}
	var request string
	err := s.change(t, func(e *entry) error {
		c, err := e.comments.AddComment(domain.FeedComment{Role: domain.CommentHuman, Text: text, ParentID: parentID}, surface.AddCommentOptions{})
		request = c.ID
		return err
	})
	if err != nil {
		return err
	}
	agent := mentioned(text)
	if agent == "" {
		agent = "claude"
	}
	s.reply(t, request, agent, domain.CommentReviewer,
		"Checked against the evidence: the claims hold, and the diff matches what the post says.",
		"已对照证据检查：结论成立，改动和帖子说的一致。")
	return nil
}

// reply adds an agent's answer to the user's comment a moment later, as
// orbd does when the user mentions an agent; static previews stay put.
func (s *Surfaces) reply(t runtime.SurfaceTarget, parentID string, agent domain.AgentID, role domain.CommentRole, en, zh string) {
	if s.orb.Static {
		return
	}
	text := en
	if s.orb.Snapshot().Settings.Language == application.SimplifiedChinese {
		text = zh
	}
	time.AfterFunc(1200*time.Millisecond, func() {
		_ = s.change(t, func(e *entry) error {
			_, err := e.comments.AddComment(domain.FeedComment{ParentID: parentID, AgentID: agent, Role: role, Text: text},
				surface.AddCommentOptions{UserTriggered: true})
			return err
		})
	})
}

// mentioned returns the first agent @mentioned in text.
func mentioned(text string) domain.AgentID {
	for _, word := range strings.Fields(text) {
		if name, ok := strings.CutPrefix(word, "@"); ok {
			name = strings.ToLower(strings.TrimRight(name, ".,;:!?，。！？"))
			switch name {
			case "claude", "codex", "cursor", "gemini":
				return domain.AgentID(name)
			}
		}
	}
	return ""
}

// SetDeleted soft-deletes a post or goal, or restores it when deleted is false.
func (s *Surfaces) SetDeleted(kind surface.Kind, id string, deleted bool) error {
	return s.change(runtime.SurfaceTarget{Kind: kind, ID: id}, func(e *entry) error {
		if deleted {
			if e.deletedAt.IsZero() {
				e.deletedAt = time.Now()
			}
			return nil
		}
		e.deletedAt = time.Time{}
		return nil
	})
}

// SetArchived archives a post or goal, or unarchives it.
func (s *Surfaces) SetArchived(kind surface.Kind, id string, archived bool) error {
	return s.change(runtime.SurfaceTarget{Kind: kind, ID: id}, func(e *entry) error {
		e.archived = archived
		return nil
	})
}

// SetDelivery pins or mutes a post.
func (s *Surfaces) SetDelivery(id string, pinned, muted bool) error {
	return s.change(runtime.PostTarget(id), func(e *entry) error {
		if e.delivery == nil {
			e.delivery = &runtime.PostDeliveryState{}
		}
		e.delivery.Pinned, e.delivery.Muted = pinned, muted
		return nil
	})
}

// Watch calls fn after every change until stop.
func (s *Surfaces) Watch(fn func(runtime.SurfaceTarget)) func() {
	s.mu.Lock()
	id := s.next
	s.next++
	s.subs[id] = fn
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.subs, id)
		s.mu.Unlock()
	}
}
