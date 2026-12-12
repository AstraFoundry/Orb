package surface

import (
	"fmt"
	"maps"
	"slices"
)

type BlockPatch struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	XML      string `json:"xml"`
}

func PatchBlock(doc Document, patch BlockPatch) (Document, error) {
	return ApplyPatches(doc, []BlockPatch{patch})
}

// ApplyPatches commits a batch against block revisions. Disjoint edits can
// share a base document, while stale or overlapping edits reject the batch.
func ApplyPatches(doc Document, patches []BlockPatch) (Document, error) {
	doc.Blocks = cloneBlocks(doc.Blocks)
	reserved := make(map[string]bool)
	targets := make(map[string]bool)
	walk(doc.Blocks, func(block *Block) { reserved[block.ID] = true })
	for _, patch := range patches {
		if targets[patch.ID] {
			return Document{}, fmt.Errorf("%w: repeated target %q", ErrConflict, patch.ID)
		}
		targets[patch.ID] = true
	}
	for _, patch := range patches {
		if err := mergeBlock(doc.Blocks, patch, targets, reserved); err != nil {
			return Document{}, err
		}
	}
	return doc, nil
}

func mergeBlock(blocks []Block, patch BlockPatch, targets, reserved map[string]bool) error {
	var target *Block
	walk(blocks, func(block *Block) {
		if block.ID == patch.ID {
			target = block
		}
	})
	if target == nil || patch.ID == "" || patch.Revision == "" || target.Revision() != patch.Revision {
		return fmt.Errorf("%w: block %q changed or is missing; reopen the document", ErrConflict, patch.ID)
	}

	descendants := make(map[string]bool)
	var overlap bool
	walk(target.Children, func(block *Block) {
		descendants[block.ID] = true
		overlap = overlap || targets[block.ID]
	})
	if overlap {
		return fmt.Errorf("%w: overlapping edit to block %q", ErrConflict, patch.ID)
	}

	replacement, err := ParseBlock([]byte(patch.XML))
	if err != nil {
		return err
	}
	if replacement.Tag != target.Tag || (replacement.ID != "" && replacement.ID != target.ID) {
		return fmt.Errorf("%w: preserve the tag and id of block %q", ErrInvalid, patch.ID)
	}
	replacement.ID, replacement.Tail = target.ID, target.Tail
	var taken string
	walk(replacement.Children, func(block *Block) {
		if reserved[block.ID] && !descendants[block.ID] {
			taken = block.ID
		}
	})
	if taken != "" {
		return fmt.Errorf("%w: block id %q belongs to another block", ErrConflict, taken)
	}
	assigned := []Block{replacement}
	if err := assignIDs(assigned, reserved); err != nil {
		return err
	}
	walk(assigned, func(block *Block) { reserved[block.ID] = true })
	*target = assigned[0]
	return nil
}

func cloneBlocks(blocks []Block) []Block {
	result := slices.Clone(blocks)
	for i := range result {
		result[i].Attrs = maps.Clone(result[i].Attrs)
		result[i].Children = cloneBlocks(result[i].Children)
	}
	return result
}

// AppendBlocks requires stable top-level IDs so a retry cannot duplicate a view.
func AppendBlocks(doc Document, fragments []string) (Document, error) {
	if len(fragments) == 0 {
		return doc, nil
	}
	blocks := slices.Clone(doc.Blocks)
	for _, fragment := range fragments {
		b, err := ParseBlock([]byte(fragment))
		if err != nil {
			return Document{}, err
		}
		if b.ID == "" {
			return Document{}, fmt.Errorf("%w: appended blocks need a stable id", ErrInvalid)
		}
		blocks = append(blocks, b)
	}
	if err := assignIDs(blocks, nil); err != nil {
		return Document{}, err
	}
	doc.Blocks = blocks
	return doc, nil
}
