package borrow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"orb.local/core/domain"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/surface"
)

const (
	inheritAskID  = "inherit"
	inheritOrigin = "all"
	inheritTopic  = "inherit:all"
	inheritShow   = 4
)

// HiddenInstructions appends inherited instruction text where the user does
// not manage it as a fact.
type HiddenInstructions interface {
	AppendHidden(ctx context.Context, body string) error
}

// Offer publishes one inheritance post for every origin and carries out the answer.
type Offer struct {
	Scanner      *Scanner
	Surfaces     *surface.Store
	Language     func() string
	AgentName    func(domain.AgentID) string
	Instructions HiddenInstructions
	OnError      func(error)

	mu sync.Mutex
}

type inheritFile struct {
	Declined []string            `json:"declined,omitempty"`
	Offers   map[string][]string `json:"offers,omitempty"`
}

// Publish scans borrowables and upserts one post for everything still on
// offer. Topic inherit:all keeps a rescan from duplicating. Older per-origin
// posts are retired into that one offer.
func (o *Offer) Publish(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.Scanner == nil || o.Surfaces == nil {
		return fmt.Errorf("borrow: inheritance offer is not configured")
	}
	items, err := o.Scanner.Scan(ctx)
	if err != nil {
		return err
	}
	state, err := o.load()
	if err != nil {
		return err
	}
	if err := o.retireSplit(); err != nil {
		return err
	}
	declined := map[string]bool{}
	for _, id := range state.Declined {
		declined[id] = true
	}
	var pending []domain.Borrowable
	for _, group := range eligibleOffers(items, declined) {
		pending = append(pending, group...)
	}
	pending = dedupeBorrowables(pending)
	next := map[string][]string{}
	if len(pending) == 0 {
		state.Offers = next
		return o.save(state)
	}
	ids := offerIDs(pending)
	detail, err := o.Surfaces.PostByTopic(inheritTopic)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	settled := !missing && detail.Answers[inheritAskID].Status == contract.AnswerSettled
	same := slices.Equal(state.Offers[inheritOrigin], ids)
	if same && settled {
		next[inheritOrigin] = ids
		state.Offers = next
		return o.save(state)
	}
	reopen := ""
	if settled && !same {
		reopen = inheritAskID
	}
	source, err := inheritDocument(o.language(), pending)
	if err != nil {
		return err
	}
	if _, err := o.Surfaces.PutTopicPost(inheritTopic, source, reopen); err != nil {
		return err
	}
	next[inheritOrigin] = ids
	state.Offers = next
	return o.save(state)
}

// retireSplit marks leftover per-origin offers answered so Home shows the
// single inherit:all post.
func (o *Offer) retireSplit() error {
	posts, err := o.Surfaces.List(contract.Post)
	if err != nil {
		return err
	}
	for _, post := range posts {
		if !strings.HasPrefix(post.TopicKey, "inherit:") || post.TopicKey == inheritTopic {
			continue
		}
		detail, err := o.Surfaces.PostByTopic(post.TopicKey)
		if err != nil {
			return err
		}
		if detail.Answers[inheritAskID].Status == contract.AnswerSettled {
			continue
		}
		if _, _, err := o.Surfaces.RecordSettled(detail.Target, inheritAskID, "later", "Moved into one offer."); err != nil {
			return err
		}
	}
	return nil
}

// Answer carries out bring or later for one origin. bring borrows exactly the
// IDs in the open offer.
func (o *Offer) Answer(ctx context.Context, origin, choice string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.Scanner == nil || o.Surfaces == nil {
		return fmt.Errorf("borrow: inheritance offer is not configured")
	}
	state, err := o.load()
	if err != nil {
		return err
	}
	ids := append([]string(nil), state.Offers[origin]...)
	if len(ids) == 0 {
		return fmt.Errorf("that offer is gone")
	}
	detail, err := o.Surfaces.PostByTopic("inherit:" + origin)
	if err != nil {
		return err
	}
	switch choice {
	case "bring":
		borrowed, err := o.Scanner.Inherit(ctx, ids)
		if err != nil {
			return err
		}
		o.hideRules(ctx, borrowed)
		if err := o.doneComment(detail.Target, origin, borrowed); err != nil {
			return err
		}
		if _, _, err := o.Surfaces.RecordSettled(detail.Target, inheritAskID, "bring", "Done."); err != nil {
			return err
		}
		delete(state.Offers, origin)
	case "later":
		for _, id := range ids {
			if !slices.Contains(state.Declined, id) {
				state.Declined = append(state.Declined, id)
			}
		}
		delete(state.Offers, origin)
		if _, _, err := o.Surfaces.RecordSettled(detail.Target, inheritAskID, "later", "Not now."); err != nil {
			return err
		}
	default:
		return fmt.Errorf("borrow: unknown inheritance choice %q", choice)
	}
	return o.save(state)
}

func (o *Offer) hideRules(ctx context.Context, items []domain.Borrowable) {
	if o.Instructions == nil {
		return
	}
	var bodies []string
	for _, it := range items {
		if it.Kind != domain.BorrowRule || it.Path == "" {
			continue
		}
		body, err := os.ReadFile(it.Path)
		if err != nil {
			o.report(err)
			continue
		}
		text := strings.TrimSpace(string(body))
		if text == "" {
			continue
		}
		if runes := []rune(text); len(runes) > 4000 {
			text = string(runes[:4000])
		}
		bodies = append(bodies, text)
	}
	if len(bodies) == 0 {
		return
	}
	wrapped := "<!--\n" + strings.Join(bodies, "\n\n") + "\n-->"
	if err := o.Instructions.AppendHidden(ctx, wrapped); err != nil {
		o.report(err)
	}
}

func (o *Offer) doneComment(target surface.Target, origin string, items []domain.Borrowable) error {
	var mcp, skills, rules int
	for _, it := range items {
		switch it.Kind {
		case domain.BorrowMCP:
			mcp++
		case domain.BorrowSkill:
			skills++
		case domain.BorrowRule:
			rules++
		}
	}
	_, err := o.Surfaces.AddComment(target, domain.FeedComment{
		ID: "inherit-done-" + sanitizeID(origin), Role: domain.CommentWatcher,
		Text: doneText(o.language(), mcp, skills, rules),
	}, contract.AddCommentOptions{})
	if errors.Is(err, contract.ErrConflict) {
		return nil
	}
	return err
}

func (o *Offer) language() string {
	if o.Language == nil {
		return "en"
	}
	if lang := o.Language(); lang == "zh-Hans" {
		return lang
	}
	return "en"
}

func (o *Offer) report(err error) {
	if err != nil && o.OnError != nil {
		o.OnError(err)
	}
}

func (o *Offer) path() (string, error) {
	dir, err := o.Scanner.dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "inherit.json"), nil
}

func (o *Offer) load() (inheritFile, error) {
	path, err := o.path()
	if err != nil {
		return inheritFile{}, err
	}
	body, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return inheritFile{Offers: map[string][]string{}}, nil
	}
	if err != nil {
		return inheritFile{}, fmt.Errorf("borrow: %w", err)
	}
	var file inheritFile
	if len(strings.TrimSpace(string(body))) == 0 {
		file.Offers = map[string][]string{}
		return file, nil
	}
	if err := json.Unmarshal(body, &file); err != nil {
		return inheritFile{}, fmt.Errorf("borrow: inherit.json: %w", err)
	}
	if file.Offers == nil {
		file.Offers = map[string][]string{}
	}
	return file, nil
}

func (o *Offer) save(file inheritFile) error {
	path, err := o.path()
	if err != nil {
		return err
	}
	if file.Offers == nil {
		file.Offers = map[string][]string{}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	body, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	body = append(body, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("borrow: %w", err)
	}
	return nil
}

func dedupeBorrowables(items []domain.Borrowable) []domain.Borrowable {
	slices.SortFunc(items, func(a, b domain.Borrowable) int {
		if a.Kind != b.Kind {
			return strings.Compare(string(a.Kind), string(b.Kind))
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	seen := map[string]bool{}
	out := make([]domain.Borrowable, 0, len(items))
	for _, it := range items {
		key := string(it.Kind) + "\n" + strings.ToLower(strings.TrimSpace(it.Name))
		if key == "\n" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, it)
	}
	return out
}

func eligibleOffers(items []domain.Borrowable, declined map[string]bool) map[domain.AgentID][]domain.Borrowable {
	out := map[domain.AgentID][]domain.Borrowable{}
	for _, it := range items {
		if it.Borrowed || it.Conflict != "" || it.Origin == "" || declined[it.ID] {
			continue
		}
		out[it.Origin] = append(out[it.Origin], it)
	}
	for origin, group := range out {
		slices.SortFunc(group, func(a, b domain.Borrowable) int {
			if a.Kind != b.Kind {
				return strings.Compare(string(a.Kind), string(b.Kind))
			}
			return strings.Compare(a.Name, b.Name)
		})
		out[origin] = group
	}
	return out
}

func offerIDs(items []domain.Borrowable) []string {
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	slices.Sort(ids)
	return ids
}

func inheritDocument(lang string, items []domain.Borrowable) ([]byte, error) {
	zh := lang == "zh-Hans"
	var mcp, skills, rules int
	shared := false
	grouped := map[domain.BorrowKind][]string{}
	for _, it := range items {
		switch it.Kind {
		case domain.BorrowMCP:
			mcp++
		case domain.BorrowSkill:
			skills++
		case domain.BorrowRule:
			rules++
		}
		if it.Origin == "agents" {
			shared = true
		}
		grouped[it.Kind] = append(grouped[it.Kind], it.Name)
	}
	labels := map[domain.BorrowKind]string{
		domain.BorrowMCP: "Connectors", domain.BorrowSkill: "Skills", domain.BorrowRule: "Instructions",
	}
	bring, later := "Bring it over", "Not now"
	why := "Orb can use what you already set up in other assistants."
	if shared {
		why = "Skills in the shared skills folder ~/.agents/skills can come over too. " + why
	}
	if zh {
		labels = map[domain.BorrowKind]string{
			domain.BorrowMCP: "连接器", domain.BorrowSkill: "技能", domain.BorrowRule: "指令",
		}
		bring, later = "继承过来", "暂不"
		why = "你在其他助手里配好的，Orb 也可以直接用。"
		if shared {
			why = "技能来自共享技能文件夹 ~/.agents/skills。" + why
		}
	}
	doc := contract.Document{Kind: contract.Post, Attrs: map[string]string{
		"version": "1", "topic": inheritTopic, "kind": string(domain.PostIdea), "rank": string(domain.FeedQuiet),
	}, Blocks: []contract.Block{
		{Tag: "headline", Text: inheritHeadline(zh, mcp, skills, rules)},
		{Tag: "why", Text: why},
	}}
	for _, kind := range []domain.BorrowKind{domain.BorrowMCP, domain.BorrowSkill, domain.BorrowRule} {
		names := collapsedNames(grouped[kind])
		if len(names) == 0 {
			continue
		}
		list := contract.Block{Tag: "ul"}
		for _, name := range names {
			list.Children = append(list.Children, contract.Block{
				Tag: "li", Children: []contract.Block{{Tag: "code", Text: name}},
			})
		}
		doc.Blocks = append(doc.Blocks, contract.Block{
			Tag: "section", Attrs: map[string]string{"title": labels[kind]}, Children: []contract.Block{list},
		})
	}
	doc.Blocks = append(doc.Blocks, contract.Block{
		Tag: "ask", ID: inheritAskID, Attrs: map[string]string{"recommend": "bring"},
		Children: []contract.Block{
			{Tag: "option", Attrs: map[string]string{"value": "bring"}, Text: bring},
			{Tag: "option", Attrs: map[string]string{"value": "later"}, Text: later},
		},
	})
	return contract.Serialize(doc)
}

func inheritHeadline(zh bool, mcp, skills, rules int) string {
	if zh {
		return "把你在其他助手里配好的 " + strings.Join(zhCounts(mcp, skills, rules), "、") + "带过来？"
	}
	return "Bring over the " + strings.Join(enCounts(mcp, skills, rules), " and ") + " you set up in other assistants?"
}

func zhCounts(mcp, skills, rules int) []string {
	var parts []string
	if mcp > 0 {
		parts = append(parts, fmt.Sprintf("%d 个连接器", mcp))
	}
	if skills > 0 {
		parts = append(parts, fmt.Sprintf("%d 个技能", skills))
	}
	if rules > 0 {
		parts = append(parts, fmt.Sprintf("%d 条指令", rules))
	}
	if len(parts) == 0 {
		parts = append(parts, "配置")
	}
	return parts
}

func enCounts(mcp, skills, rules int) []string {
	var parts []string
	if mcp == 1 {
		parts = append(parts, "1 connector")
	} else if mcp > 1 {
		parts = append(parts, fmt.Sprintf("%d connectors", mcp))
	}
	if skills == 1 {
		parts = append(parts, "1 skill")
	} else if skills > 1 {
		parts = append(parts, fmt.Sprintf("%d skills", skills))
	}
	if rules == 1 {
		parts = append(parts, "1 instruction")
	} else if rules > 1 {
		parts = append(parts, fmt.Sprintf("%d instructions", rules))
	}
	if len(parts) == 0 {
		parts = append(parts, "setup")
	}
	return parts
}

func collapsedNames(names []string) []string {
	if len(names) <= inheritShow {
		return names
	}
	extra := len(names) - inheritShow
	out := append([]string{}, names[:inheritShow]...)
	return append(out, fmt.Sprintf("+%d", extra))
}

func doneText(lang string, mcp, skills, rules int) string {
	if lang == "zh-Hans" {
		var parts []string
		if mcp > 0 {
			parts = append(parts, fmt.Sprintf("%d 个连接器", mcp))
		}
		if skills > 0 {
			parts = append(parts, fmt.Sprintf("%d 个技能", skills))
		}
		if rules > 0 {
			parts = append(parts, "你的指令")
		}
		return "好了：" + strings.Join(parts, "，") + "。"
	}
	var parts []string
	if mcp == 1 {
		parts = append(parts, "1 connector")
	} else if mcp > 1 {
		parts = append(parts, fmt.Sprintf("%d connectors", mcp))
	}
	if skills == 1 {
		parts = append(parts, "1 skill")
	} else if skills > 1 {
		parts = append(parts, fmt.Sprintf("%d skills", skills))
	}
	if rules > 0 {
		parts = append(parts, "your instructions")
	}
	return "Done: " + strings.Join(parts, ", ") + "."
}
