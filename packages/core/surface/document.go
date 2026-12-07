// Package surface defines Orb's LiteXML documents and server-owned interaction state.
package surface

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

type Kind string

const (
	Goal Kind = "goal"
	Post Kind = "post"
)

const MaxDocumentBytes = 1 << 20

var (
	ErrInvalid  = errors.New("invalid surface")
	ErrConflict = errors.New("surface conflict")
)

type Document struct {
	Kind   Kind              `json:"kind"`
	Attrs  map[string]string `json:"attrs,omitempty"`
	Blocks []Block           `json:"blocks"`
}

// Text precedes the first child. Each child's Tail follows that child, so
// inline markup can be edited and rendered without reordering the prose.
type Block struct {
	ID       string            `json:"id"`
	Tag      string            `json:"tag"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Text     string            `json:"text,omitempty"`
	Children []Block           `json:"children,omitempty"`
	Tail     string            `json:"tail,omitempty"`
	Line     int               `json:"-"`
}

type OutlineItem struct {
	ID       string        `json:"id"`
	Tag      string        `json:"tag"`
	Label    string        `json:"label,omitempty"`
	Revision string        `json:"revision"`
	Children []OutlineItem `json:"children,omitempty"`
}

func Parse(data []byte) (Document, error) {
	root, err := parseElement(data)
	if err != nil {
		return Document{}, err
	}
	kind := Kind(root.Tag)
	if (kind != Goal && kind != Post) || strings.TrimSpace(root.Text) != "" {
		return Document{}, fmt.Errorf("%w: expected a goal or post root with block content", ErrInvalid)
	}
	if root.ID != "" {
		root.Attrs["id"] = root.ID
	}
	for i := range root.Children {
		if strings.TrimSpace(root.Children[i].Tail) != "" {
			return Document{}, fmt.Errorf("%w: text outside a root block", ErrInvalid)
		}
		root.Children[i].Tail = ""
	}
	if err := assignIDs(root.Children, nil); err != nil {
		return Document{}, err
	}
	return Document{Kind: kind, Attrs: root.Attrs, Blocks: root.Children}, nil
}

// ParseBlock parses a single replacement element. New IDs are assigned when
// the replacement is merged into its document.
func ParseBlock(data []byte) (Block, error) { return parseElement(data) }

func parseElement(data []byte) (Block, error) {
	if len(data) > MaxDocumentBytes {
		return Block{}, fmt.Errorf("%w: XML exceeds the size limit", ErrInvalid)
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var root *Block
	var stack []*Block
	for {
		line, _ := decoder.InputPos()
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Block{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			if len(stack) >= 64 || token.Name.Space != "" {
				return Block{}, fmt.Errorf("%w: unsupported XML nesting or namespace at line %d", ErrInvalid, line)
			}
			block := Block{Tag: token.Name.Local, Attrs: make(map[string]string), Line: line}
			for _, attr := range token.Attr {
				key := attr.Name.Local
				if _, exists := block.Attrs[key]; exists || attr.Name.Space != "" || key == "xmlns" {
					return Block{}, fmt.Errorf("%w: duplicate or namespaced attribute at line %d", ErrInvalid, line)
				}
				block.Attrs[key] = attr.Value
			}
			block.ID = block.Attrs["id"]
			if id, exists := block.Attrs["id"]; exists && id == "" {
				return Block{}, fmt.Errorf("%w: empty block id at line %d", ErrInvalid, line)
			}
			delete(block.Attrs, "id")
			if len(stack) == 0 {
				if root != nil {
					return Block{}, fmt.Errorf("%w: multiple XML roots", ErrInvalid)
				}
				root = &block
				stack = append(stack, root)
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, block)
				stack = append(stack, &parent.Children[len(parent.Children)-1])
			}
		case xml.EndElement:
			block := stack[len(stack)-1]
			normalizeSpacing(block)
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 {
				if strings.TrimSpace(string(token)) != "" {
					return Block{}, fmt.Errorf("%w: text outside the XML root", ErrInvalid)
				}
				continue
			}
			block := stack[len(stack)-1]
			if count := len(block.Children); count != 0 {
				block.Children[count-1].Tail += string(token)
			} else {
				block.Text += string(token)
			}
		case xml.Comment:
		default:
			return Block{}, fmt.Errorf("%w: XML directives and processing instructions are unsupported at line %d", ErrInvalid, line)
		}
	}
	if root == nil {
		return Block{}, fmt.Errorf("%w: missing XML root", ErrInvalid)
	}
	return *root, nil
}

func normalizeSpacing(block *Block) {
	switch block.Tag {
	case "section", "takeaways", "ul", "ol", "table", "tr", "steps", "ask", "details", "alert":
		for _, child := range block.Children {
			if slices.Contains(strings.Fields(inlineTags), child.Tag) {
				return
			}
		}
		if strings.TrimSpace(block.Text) == "" {
			block.Text = ""
		}
		for i := range block.Children {
			if strings.TrimSpace(block.Children[i].Tail) == "" {
				block.Children[i].Tail = ""
			}
		}
	}
}

func walk(blocks []Block, visit func(*Block)) {
	for i := range blocks {
		block := &blocks[i]
		visit(block)
		walk(block.Children, visit)
	}
}

func assignIDs(blocks []Block, reserved map[string]bool) error {
	seen := make(map[string]bool)
	var duplicate string
	walk(blocks, func(block *Block) {
		if block.ID != "" {
			if seen[block.ID] {
				duplicate = block.ID
			}
			seen[block.ID] = true
		}
	})
	if duplicate != "" {
		return fmt.Errorf("%w: duplicate block id %q", ErrInvalid, duplicate)
	}
	next := 0
	walk(blocks, func(block *Block) {
		for block.ID == "" && block.Tag != "ask" {
			next++
			id := "b-" + strconv.Itoa(next)
			if !seen[id] && !reserved[id] {
				block.ID = id
				seen[id] = true
			}
		}
	})
	return nil
}

// Serialize produces canonical LiteXML, including stable IDs and sorted attributes.
func Serialize(doc Document) ([]byte, error) {
	if doc.Kind != Goal && doc.Kind != Post {
		return nil, fmt.Errorf("%w: unknown document kind %q", ErrInvalid, doc.Kind)
	}
	blocks := cloneBlocks(doc.Blocks)
	if err := assignIDs(blocks, nil); err != nil {
		return nil, err
	}
	return encode(Block{Tag: string(doc.Kind), Attrs: doc.Attrs, Children: blocks})
}

func encode(block Block) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := xml.NewEncoder(&buffer)
	if err := encodeBlock(encoder, block); err != nil {
		return nil, fmt.Errorf("%w: encode LiteXML: %w", ErrInvalid, err)
	}
	if err := encoder.Close(); err != nil {
		return nil, fmt.Errorf("close XML encoder: %w", err)
	}
	return buffer.Bytes(), nil
}

func encodeBlock(encoder *xml.Encoder, block Block) error {
	start := xml.StartElement{Name: xml.Name{Local: block.Tag}}
	keys := make([]string, 0, len(block.Attrs)+1)
	for key := range block.Attrs {
		if key != "id" || block.ID == "" {
			keys = append(keys, key)
		}
	}
	if block.ID != "" {
		keys = append(keys, "id")
	}
	slices.Sort(keys)
	for _, key := range keys {
		value := block.Attrs[key]
		if key == "id" && block.ID != "" {
			value = block.ID
		}
		start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: key}, Value: value})
	}
	if err := encoder.EncodeToken(start); err != nil {
		return err
	}
	if err := encoder.EncodeToken(xml.CharData(block.Text)); err != nil {
		return err
	}
	for _, child := range block.Children {
		if err := encodeBlock(encoder, child); err != nil {
			return err
		}
		if err := encoder.EncodeToken(xml.CharData(child.Tail)); err != nil {
			return err
		}
	}
	return encoder.EncodeToken(start.End())
}

func (doc Document) Outline() []OutlineItem { return outline(doc.Blocks) }

func outline(blocks []Block) []OutlineItem {
	items := make([]OutlineItem, 0, len(blocks))
	for _, block := range blocks {
		label := block.Attrs["title"]
		if label == "" {
			label = block.Text
		}
		const maxLabelRunes = 96
		if runes := []rune(strings.Join(strings.Fields(label), " ")); len(runes) > maxLabelRunes {
			label = string(runes[:maxLabelRunes])
		} else {
			label = string(runes)
		}
		items = append(items, OutlineItem{
			ID: block.ID, Tag: block.Tag, Label: label, Revision: block.Revision(), Children: outline(block.Children),
		})
	}
	return items
}

func (block Block) Revision() string {
	data, err := encode(block)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (doc Document) Block(id string) (Block, bool) {
	var found *Block
	walk(doc.Blocks, func(block *Block) {
		if block.ID == id {
			found = block
		}
	})
	if found == nil {
		return Block{}, false
	}
	return *found, true
}

// PlainText returns the text of a block and its inline children in reading order.
func (block Block) PlainText() string {
	var result strings.Builder
	var visit func(Block)
	visit = func(b Block) {
		result.WriteString(b.Text)
		for _, child := range b.Children {
			visit(child)
			result.WriteString(child.Tail)
		}
	}
	visit(block)
	return result.String()
}
