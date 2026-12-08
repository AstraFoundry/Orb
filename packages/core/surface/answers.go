package surface

import (
	"fmt"
	"strings"
	"time"
)

type AnswerStatus string

const (
	AnswerDraft     AnswerStatus = "draft"
	AnswerSubmitted AnswerStatus = "submitted"
	AnswerSettled   AnswerStatus = "settled"
)

type AskAnswer struct {
	AskID     string       `json:"askId"`
	Value     string       `json:"value"`
	Status    AnswerStatus `json:"status"`
	Note      string       `json:"note,omitempty"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

type Answers map[string]AskAnswer

// Save records a human draft or submission for a current ask option.
func (answers Answers) Save(doc Document, askID, value string, status AnswerStatus, now time.Time) (AskAnswer, error) {
	if status != AnswerDraft && status != AnswerSubmitted {
		return AskAnswer{}, fmt.Errorf("%w: use draft or submitted", ErrInvalid)
	}
	if _, ok := doc.AskOption(askID, value); !ok {
		return AskAnswer{}, fmt.Errorf("%w: choose an existing ask option", ErrInvalid)
	}
	if current := answers[askID]; current.Status == AnswerSubmitted || current.Status == AnswerSettled {
		if current.Status == status && current.Value == value {
			return current, nil
		}
		return AskAnswer{}, fmt.Errorf("%w: the answer already left draft", ErrConflict)
	}
	answer := AskAnswer{AskID: askID, Value: value, Status: status, UpdatedAt: now.UTC()}
	answers[askID] = answer
	return answer, nil
}

func (answers Answers) Settle(askID, note string, now time.Time) (AskAnswer, error) {
	answer := answers[askID]
	if answer.Status != AnswerSubmitted {
		return AskAnswer{}, fmt.Errorf("%w: only submitted answers can be settled", ErrConflict)
	}
	if strings.TrimSpace(note) == "" {
		return AskAnswer{}, fmt.Errorf("%w: include a settlement note", ErrInvalid)
	}
	answer.Status, answer.Note, answer.UpdatedAt = AnswerSettled, note, now.UTC()
	answers[askID] = answer
	return answer, nil
}

// RecordSettled marks an ask answered, including when the choice was made
// outside the surface. An empty value means it was dismissed. Repeating a
// settlement keeps the stored choice; a later call may fill in an empty value.
func (answers Answers) RecordSettled(askID, value, note string, now time.Time) (AskAnswer, error) {
	if strings.TrimSpace(askID) == "" {
		return AskAnswer{}, fmt.Errorf("%w: missing ask", ErrInvalid)
	}
	if strings.TrimSpace(note) == "" {
		return AskAnswer{}, fmt.Errorf("%w: include a settlement note", ErrInvalid)
	}
	current := answers[askID]
	if current.Status == AnswerSettled {
		if current.Value == "" && value != "" {
			current.Value, current.Note, current.UpdatedAt = value, note, now.UTC()
			answers[askID] = current
		}
		return answers[askID], nil
	}
	if value == "" {
		value = current.Value
	}
	answer := AskAnswer{AskID: askID, Value: value, Status: AnswerSettled, Note: note, UpdatedAt: now.UTC()}
	answers[askID] = answer
	return answer, nil
}

func (doc Document) AskOption(askID, value string) (Block, bool) {
	if ask, ok := doc.Block(askID); ok && ask.Tag == "ask" {
		for _, child := range ask.Children {
			if child.Tag == "option" && child.Attrs["value"] == value {
				return child, true
			}
		}
	}
	return Block{}, false
}
