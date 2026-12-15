// Package surface provides orbd's local Goal and Feed services.
package surface

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"orb.local/core/domain"
	"orb.local/core/goal"
	contract "orb.local/core/surface"
	"orb.local/orbd/infrastructure/store"
)

const maxAssetBytes = 16 << 20

type Target struct {
	Kind contract.Kind `json:"kind"`
	ID   string        `json:"id"`
}

type Summary struct {
	Target
	Headline  string            `json:"headline"`
	TopicKey  string            `json:"topicKey,omitempty"`
	GoalID    domain.GoalID     `json:"goalId,omitempty"`
	PostKind  domain.PostKind   `json:"postKind,omitempty"`
	Rank      domain.FeedRank   `json:"rank,omitempty"`
	Status    domain.GoalStatus `json:"status,omitempty"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

type Detail struct {
	Board   *goal.Board   `json:"board,omitempty"`
	Results []goal.Result `json:"results,omitempty"`
	Summary
	Document contract.Document     `json:"document"`
	Comments contract.CommentState `json:"comments"`
	Answers  contract.Answers      `json:"answers"`
	Sessions *GoalSessions         `json:"sessions,omitempty"`
	Tasks    *GoalTasksState       `json:"tasks,omitempty"`
	Worktree *GoalWorktree         `json:"worktree,omitempty"`
	Delivery *PostDelivery         `json:"delivery,omitempty"`

	goalOwner    string
	goalArchived bool
	postArchived bool
	goalMuted    bool
	deletedAt    time.Time
}

type Update struct {
	Title    string `json:"title,omitempty"`
	Revision int64  `json:"revision,omitempty"`
	Target
	Type string `json:"type"`
}

type StoreOptions struct {
	Journal        *store.Store
	EvidenceExists func(domain.EvidenceRef) bool
}

type Store struct {
	admission   sync.Mutex
	cursors     map[string]readingCursor
	order       []string
	scan        sync.Mutex
	research    chan struct{}
	dataDir     string
	options     StoreOptions
	mu          sync.Mutex
	subscribers map[chan Update]struct{}
	// Widgets resolves plugin widget blocks. WidgetLines lists the ones
	// that are on, for the writing spec. Both are nil until the plugin host
	// is bound.
	Widgets     contract.WidgetCatalog
	WidgetLines func() []contract.WidgetLine
	// PromptExtra is composed plugin text for the surface.writing slot.
	PromptExtra func() string
}

func NewStore(dataDir string, opts StoreOptions) (*Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("%w: surface data directory is required", contract.ErrInvalid)
	}
	dir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve surface data directory: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create surface data directory: %w", err)
	}
	return &Store{research: make(chan struct{}, 1), dataDir: dir, options: opts, subscribers: make(map[chan Update]struct{})}, nil
}

type CheckError struct {
	Issues []contract.Issue `json:"issues"`
}

func (e *CheckError) Error() string { return "orb-check rejected the surface" }
func (e *CheckError) Unwrap() error { return contract.ErrInvalid }

var targetID = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$")

func collection(kind contract.Kind) (string, error) {
	switch kind {
	case contract.Goal:
		return "goals", nil
	case contract.Post:
		return "feed", nil
	default:
		return "", fmt.Errorf("%w: unknown surface kind", contract.ErrInvalid)
	}
}

func (s *Store) openTarget(target Target, create bool) (*os.Root, error) {
	base, err := collection(target.Kind)
	if err != nil {
		return nil, err
	}
	if !targetID.MatchString(target.ID) {
		return nil, fmt.Errorf("%w: invalid surface ID", contract.ErrInvalid)
	}
	root, err := os.OpenRoot(s.dataDir)
	if err != nil {
		return nil, fmt.Errorf("open surface storage: %w", err)
	}
	defer root.Close()
	return openDir(root, base+"/"+target.ID, create)
}

func openDir(root *os.Root, name string, create bool) (*os.Root, error) {
	if create {
		// Create one component at a time so an existing link is never followed
		// while creating the directories below it.
		parts := strings.Split(name, "/")
		for i := range parts {
			relative := strings.Join(parts[:i+1], "/")
			if err := root.Mkdir(relative, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, fmt.Errorf("create surface directory: %w", err)
			}
			if err := checkFileType(root, relative, true); err != nil {
				return nil, err
			}
		}
	} else if err := checkFileType(root, name, true); err != nil {
		return nil, err
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("open surface directory: %w", err)
	}
	return dir, nil
}

func checkFileType(root *os.Root, name string, directory bool) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return fmt.Errorf("inspect surface path: %w", err)
		}
		if i < len(parts)-1 || directory {
			if info.IsDir() {
				continue
			}
		} else if info.Mode().IsRegular() {
			continue
		}
		return fmt.Errorf("%w: unexpected surface path type", contract.ErrInvalid)
	}
	return nil
}

func readFile(root *os.Root, name string, limit int64) ([]byte, time.Time, error) {
	if err := checkFileType(root, name, false); err != nil {
		return nil, time.Time{}, err
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("open surface file: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("stat surface file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, time.Time{}, fmt.Errorf("%w: invalid surface file type or size", contract.ErrInvalid)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("read surface file: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, time.Time{}, fmt.Errorf("%w: surface file exceeds size limit", contract.ErrInvalid)
	}
	return data, info.ModTime().UTC(), nil
}

func atomicWrite(root *os.Root, name string, data []byte) error {
	temp := ".surface-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create temporary surface file: %w", err)
	}
	defer root.Remove(temp)
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("write surface file: %w", err)
	}
	if err := root.Rename(temp, name); err != nil {
		return fmt.Errorf("replace surface file: %w", err)
	}
	return nil
}

func readDocument(root *os.Root, target Target) (contract.Document, time.Time, error) {
	data, updated, err := readFile(root, string(target.Kind)+".xml", contract.MaxDocumentBytes)
	if err != nil {
		return contract.Document{}, time.Time{}, err
	}
	doc, err := contract.Parse(data)
	if err != nil {
		return contract.Document{}, time.Time{}, err
	}
	if err := bindDocument(&doc, target); err != nil {
		return contract.Document{}, time.Time{}, err
	}
	return doc, updated, nil
}

func bindDocument(doc *contract.Document, target Target) error {
	if doc.Kind != target.Kind || (doc.Attrs["id"] != "" && doc.Attrs["id"] != target.ID) {
		return fmt.Errorf("%w: document kind or ID differs from the target", contract.ErrInvalid)
	}
	doc.Attrs["id"] = target.ID
	return nil
}

// CreateDocument validates and saves a new contract. Existing documents can
// only change by revision-checked patches.
func (s *Store) CreateDocument(target Target, source []byte) (contract.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.createDocument(target, source)
	if err == nil {
		err = s.projectGoal(target)
	}
	return doc, err
}

func (s *Store) createDocument(target Target, source []byte) (contract.Document, error) {
	doc, err := contract.Parse(source)
	if err != nil {
		return contract.Document{}, err
	}
	if err := bindDocument(&doc, target); err != nil {
		return contract.Document{}, err
	}
	root, err := s.openTarget(target, true)
	if err != nil {
		return contract.Document{}, err
	}
	defer root.Close()
	filename := string(target.Kind) + ".xml"
	if _, err := root.Lstat(filename); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return contract.Document{}, fmt.Errorf("inspect surface document: %w", err)
		}
		return contract.Document{}, fmt.Errorf("%w: surface already exists; use block patches", contract.ErrConflict)
	}
	for _, name := range []string{"assets", ".state"} {
		dir, err := openDir(root, name, true)
		if err != nil {
			return contract.Document{}, err
		}
		dir.Close()
	}
	return s.saveDocument(root, target, doc)
}

func (s *Store) PatchDocument(target Target, patches []contract.BlockPatch) (contract.Document, error) {
	return s.editDocument(target, patches, nil)
}

func (s *Store) editDocument(target Target, patches []contract.BlockPatch, additions []string) (contract.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openTarget(target, false)
	if err != nil {
		return contract.Document{}, err
	}
	defer root.Close()
	doc, _, err := readDocument(root, target)
	if err != nil {
		return contract.Document{}, err
	}
	doc, err = contract.ApplyPatches(doc, patches)
	if err != nil {
		return contract.Document{}, err
	}
	doc, err = contract.AppendBlocks(doc, additions)
	if err != nil {
		return contract.Document{}, err
	}
	var answers contract.Answers
	if err := readState(root, "answers.json", &answers); err != nil {
		return contract.Document{}, err
	}
	for _, answer := range answers {
		if _, ok := doc.AskOption(answer.AskID, answer.Value); !ok {
			return contract.Document{}, fmt.Errorf("%w: preserve the answered option for %q", contract.ErrConflict, answer.AskID)
		}
	}
	var comments contract.CommentState
	if err := readState(root, "comments.json", &comments); err != nil {
		return contract.Document{}, err
	}
	for _, thread := range comments.Threads {
		if thread.BlockID != "" {
			if _, ok := doc.Block(thread.BlockID); !ok {
				return contract.Document{}, fmt.Errorf("%w: preserve annotated block %q", contract.ErrConflict, thread.BlockID)
			}
		}
	}
	saved, err := s.saveDocument(root, target, doc)
	if err == nil {
		err = s.projectGoal(target)
	}
	return saved, err
}

func (s *Store) saveDocument(root *os.Root, target Target, doc contract.Document) (contract.Document, error) {
	if issues := contract.Validate(doc, s.validation(root)); len(issues) != 0 {
		return contract.Document{}, &CheckError{Issues: issues}
	}
	data, err := contract.Serialize(doc)
	if err != nil {
		return contract.Document{}, err
	}
	doc, err = contract.Parse(data)
	if err != nil {
		return contract.Document{}, err
	}
	if err := atomicWrite(root, string(target.Kind)+".xml", data); err != nil {
		return contract.Document{}, err
	}
	counts := map[string]int{}
	var count func([]contract.Block)
	count = func(blocks []contract.Block) {
		for _, b := range blocks {
			switch b.Tag {
			case "table", "chart", "mermaid", "diff", "dynamic", "img", "steps":
				counts[b.Tag]++
			}
			count(b.Children)
		}
	}
	count(doc.Blocks)
	slog.Info("surface saved", "kind", target.Kind, "visual", len(counts) > 0, "views", counts)
	s.publish(Update{Target: target, Type: "document"})
	return doc, nil
}

func (s *Store) Check(target Target, source []byte) ([]contract.Issue, error) {
	doc, err := contract.Parse(source)
	if err != nil {
		return nil, err
	}
	return s.checkDocument(target, doc)
}

func (s *Store) checkDocument(target Target, doc contract.Document) ([]contract.Issue, error) {
	if err := bindDocument(&doc, target); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openTarget(target, false)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if root != nil {
		defer root.Close()
	}
	return contract.Validate(doc, s.validation(root)), nil
}

func (s *Store) writingSpec(kind contract.Kind) string {
	spec := contract.Layer1WritingSpec(kind)
	if s == nil {
		return spec
	}
	if s.WidgetLines != nil {
		spec = contract.WritingSpecWithWidgets(spec, s.WidgetLines())
	}
	if s.PromptExtra != nil {
		if extra := strings.TrimSpace(s.PromptExtra()); extra != "" {
			spec += "\n\n" + extra
		}
	}
	return spec
}

func (s *Store) validation(root *os.Root) contract.ValidateOptions {
	return contract.ValidateOptions{
		Widgets:        s.Widgets,
		EvidenceExists: s.evidenceExists,
		AssetExists: func(name string) bool {
			if root == nil {
				return false
			}
			assets, err := openDir(root, "assets", false)
			if err != nil {
				return false
			}
			defer assets.Close()
			return checkFileType(assets, strings.TrimPrefix(name, "assets/"), false) == nil
		},
		ReadAsset: func(name string) ([]byte, error) {
			return readAsset(root, name)
		},
	}
}

func (s *Store) evidenceExists(ref domain.EvidenceRef) bool {
	return s.options.EvidenceExists != nil && s.options.EvidenceExists(ref)
}

// WriteAsset is the only non-contract write exposed to artifact authors.
func (s *Store) WriteAsset(target Target, name string, data []byte) error {
	if !contract.ValidAssetPath(name) || len(data) > maxAssetBytes {
		return fmt.Errorf("%w: invalid asset path or size", contract.ErrInvalid)
	}
	if htmlAsset(name) {
		if err := contract.ValidateDynamicAsset(data); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeAsset(target, name, data)
}

// writeAsset stores validated bytes with s.mu held.
func (s *Store) writeAsset(target Target, name string, data []byte) error {
	root, err := s.openTarget(target, true)
	if err != nil {
		return err
	}
	defer root.Close()
	assets, err := openDir(root, "assets", true)
	if err != nil {
		return err
	}
	defer assets.Close()
	relative := strings.TrimPrefix(name, "assets/")
	dir := assets
	if parent := filepath.ToSlash(filepath.Dir(relative)); parent != "." {
		dir, err = openDir(assets, parent, true)
		if err != nil {
			return err
		}
		defer dir.Close()
	}
	if err := atomicWrite(dir, filepath.Base(name), data); err != nil {
		return err
	}
	s.publish(Update{Target: target, Type: "asset"})
	return nil
}

func (s *Store) ReadAsset(target Target, name string) ([]byte, error) {
	if !contract.ValidAssetPath(name) {
		return nil, fmt.Errorf("%w: invalid asset path", contract.ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.openTarget(target, false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if s.isStory(target) {
		st, err := s.options.Journal.Story(target.ID)
		if err != nil {
			return nil, err
		}
		if name != st.Preview.Asset {
			return nil, fs.ErrNotExist
		}
		data, err := readAsset(root, name)
		if err != nil || !decodable(data, st.Preview.Digest) {
			return nil, fs.ErrNotExist
		}
		return data, nil
	}
	return readAsset(root, name)
}

func readAsset(root *os.Root, name string) ([]byte, error) {
	assets, err := openDir(root, "assets", false)
	if err != nil {
		return nil, err
	}
	defer assets.Close()
	data, _, err := readFile(assets, strings.TrimPrefix(name, "assets/"), maxAssetBytes)
	return data, err
}

func htmlAsset(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".html" || ext == ".htm"
}

func (s *Store) Detail(target Target) (Detail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkStory(target); err != nil {
		return Detail{}, err
	}
	d, err := s.detail(target)
	if err == nil {
		err = s.boardDetail(&d)
	}
	if err == nil && d.Board != nil {
		d.Results, err = s.options.Journal.BoardResults(domain.GoalID(target.ID), d.goalOwner)
	}
	return d, err
}

// PostByTopic returns the post stored under a topic key.
func (s *Store) PostByTopic(topic string) (Detail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.list(contract.Post)
	if err != nil {
		return Detail{}, err
	}
	for _, item := range items {
		if item.TopicKey == topic {
			return s.detail(item.Target)
		}
	}
	return Detail{}, fs.ErrNotExist
}

// PutTopicPost creates or replaces the post for a topic. reopenAsk clears a
// settled answer so a changed offer can be answered again.
func (s *Store) PutTopicPost(topic string, source []byte, reopenAsk string) (Detail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.list(contract.Post)
	if err != nil {
		return Detail{}, err
	}
	var target Target
	found := false
	for _, item := range items {
		if item.TopicKey == topic {
			target = item.Target
			found = true
			break
		}
	}
	if !found {
		target = topicTarget("", topic)
		if _, err := s.createDocument(target, source); err != nil {
			return Detail{}, err
		}
		return s.detail(target)
	}
	doc, err := contract.Parse(source)
	if err != nil {
		return Detail{}, err
	}
	if err := bindDocument(&doc, target); err != nil {
		return Detail{}, err
	}
	root, err := s.openTarget(target, false)
	if err != nil {
		return Detail{}, err
	}
	defer root.Close()
	if _, err := s.saveDocument(root, target, doc); err != nil {
		return Detail{}, err
	}
	if reopenAsk != "" {
		answers := make(contract.Answers)
		if err := readState(root, "answers.json", &answers); err != nil {
			return Detail{}, err
		}
		if _, ok := answers[reopenAsk]; ok {
			delete(answers, reopenAsk)
			if err := writeState(root, "answers.json", answers); err != nil {
				return Detail{}, err
			}
			s.publish(Update{Target: target, Type: "answer"})
		}
	}
	return readDetail(root, target)
}

func (s *Store) detail(target Target) (Detail, error) {
	root, err := s.openTarget(target, false)
	if err != nil {
		return Detail{}, err
	}
	defer root.Close()
	return readDetail(root, target)
}

func readDetail(root *os.Root, target Target) (Detail, error) {
	doc, updated, err := readDocument(root, target)
	if err != nil {
		return Detail{}, err
	}
	result := Detail{
		Summary: Summary{Target: target, UpdatedAt: updated, TopicKey: doc.Attrs["topic"],
			GoalID: domain.GoalID(doc.Attrs["goal"]), PostKind: domain.PostKind(doc.Attrs["kind"]),
			Rank: domain.FeedRank(doc.Attrs["rank"]), Status: domain.GoalStatus(doc.Attrs["status"])},
		Document: doc,
		Comments: contract.CommentState{Threads: []contract.CommentThread{}},
		Answers:  make(contract.Answers),
	}
	for _, block := range doc.Blocks {
		if block.Tag == "headline" {
			result.Headline = strings.TrimSpace(block.PlainText())
			break
		}
	}
	comments := diskComments{CommentState: result.Comments}
	if err := readState(root, "comments.json", &comments); err != nil {
		return Detail{}, err
	}
	result.Comments = comments.CommentState
	if rankPriority(comments.Rank) > rankPriority(result.Rank) {
		result.Rank = comments.Rank
	}
	if err := readState(root, "answers.json", &result.Answers); err != nil {
		return Detail{}, err
	}
	for _, thread := range result.Comments.Threads {
		for _, comment := range thread.Comments {
			if comment.CreatedAt.After(result.UpdatedAt) {
				result.UpdatedAt = comment.CreatedAt
			}
		}
	}
	if err := loadRuntimeState(root, &result); err != nil {
		return Detail{}, err
	}
	return result, nil
}

// List returns the posts or goals, most recent first. Deleted items and
// archived posts are left out; an archived goal stays, with status archived.
func (s *Store) List(kind contract.Kind) ([]Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list(kind)
}

// ListArchived returns only the posts or goals the user archived (and did
// not delete), most recent first.
func (s *Store) ListArchived(kind contract.Kind) ([]Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listWhere(kind, func(d Detail) bool { return d.postArchived || d.goalArchived })
}

// list is List for callers that hold s.mu.
func (s *Store) list(kind contract.Kind) ([]Summary, error) {
	return s.listWhere(kind, func(d Detail) bool { return !d.postArchived })
}

func (s *Store) listWhere(kind contract.Kind, keep func(Detail) bool) ([]Summary, error) {
	name, err := collection(kind)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.dataDir)
	if err != nil {
		return nil, fmt.Errorf("open surface storage: %w", err)
	}
	defer root.Close()
	dir, err := openDir(root, name, false)
	if errors.Is(err, fs.ErrNotExist) {
		return []Summary{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("list surfaces: %w", err)
	}
	items := make([]Summary, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !targetID.MatchString(entry.Name()) {
			continue
		}
		if s.isStory(Target{Kind: kind, ID: entry.Name()}) {
			continue
		}
		detail, err := s.detail(Target{Kind: kind, ID: entry.Name()})
		if errors.Is(err, fs.ErrNotExist) {
			continue // A directory may only contain staged assets.
		}
		if err != nil {
			return nil, err
		}
		if !detail.deletedAt.IsZero() || !keep(detail) {
			continue
		}
		if s.options.Journal != nil && kind == contract.Goal {
			b, e := s.options.Journal.Board(domain.GoalID(detail.ID), 0)
			if e == nil {
				detail.Headline = b.Title
				if b.UpdatedAt.After(detail.UpdatedAt) {
					detail.UpdatedAt = b.UpdatedAt
				}
				if !detail.goalArchived {
					if b.State == "completed" {
						detail.Status = domain.GoalCompleted
					} else if detail.Status == domain.GoalCompleted {
						detail.Status = domain.GoalActive
					}
				}
			} else if !errors.Is(e, goal.ErrNotFound) {
				return nil, e
			}
		}
		items = append(items, detail.Summary)
	}
	slices.SortFunc(items, func(a, b Summary) int {
		if a.UpdatedAt.Equal(b.UpdatedAt) {
			return strings.Compare(a.ID, b.ID)
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return items, nil
}

func (s *Store) subscribe() (<-chan Update, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan Update, 32)
	s.subscribers[ch] = struct{}{}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subscribers, ch)
	}
}

func (s *Store) publish(update Update) {
	for ch := range s.subscribers {
		select {
		case ch <- update:
		default:
			// Disconnect slow consumers so reconnecting clients reload their view.
			delete(s.subscribers, ch)
			close(ch)
		}
	}
}

func readState(root *os.Root, name string, value any) error {
	_, err := readStatePresent(root, name, value)
	return err
}

func readStatePresent(root *os.Root, name string, value any) (bool, error) {
	data, _, err := readFile(root, ".state/"+name, maxAssetBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return false, fmt.Errorf("decode surface state: %w", err)
	}
	return true, nil
}

func writeState(root *os.Root, name string, value any) error {
	state, err := openDir(root, ".state", true)
	if err != nil {
		return err
	}
	defer state.Close()
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode surface state: %w", err)
	}
	if len(data) > maxAssetBytes {
		return fmt.Errorf("%w: surface state exceeds size limit", contract.ErrInvalid)
	}
	return atomicWrite(state, name, data)
}
