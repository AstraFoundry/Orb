// Package orbstyle is Orb's design profile (ADR 028): what the Orb is made
// of, its color, its face, its resting mood and how lively it moves, and
// the vocabulary of expressions and gestures it can play. The user sets it
// in Settings and Orb may change it itself; both go through Patch, which
// checks every value. Rendering lives in the desktop's orb widget; this
// package is the contract.
package orbstyle

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Material is what the ball is made of.
type Material string

const (
	// Ceramic is glazed porcelain lit by a softbox: Orb's own look.
	Ceramic Material = "ceramic"
	// Glass is a clear shell over a glowing core.
	Glass Material = "glass"
	// Pearl is nacre: soft gloss with a thin-film shimmer at the rim.
	Pearl Material = "pearl"
	// Metal is polished: dark diffuse, colored reflections.
	Metal Material = "metal"
	// Clay is matte and soft, with no reflection.
	Clay Material = "clay"
)

// Materials lists every material in menu order.
var Materials = []Material{Ceramic, Glass, Pearl, Metal, Clay}

// Eyes is how the face draws its eyes.
type Eyes string

const (
	// Capsule eyes are tall rounded pills.
	Capsule Eyes = "capsule"
	// Round eyes are circles.
	Round Eyes = "round"
	// Visor eyes are one wide band.
	Visor Eyes = "visor"
	// NoFace draws no eyes: the plain ball.
	NoFace Eyes = "none"
)

// EyeStyles lists every eye style in menu order.
var EyeStyles = []Eyes{Capsule, Round, Visor, NoFace}

// Expression is a face Orb can make.
type Expression string

const (
	Neutral     Expression = "neutral"
	Attentive   Expression = "attentive"
	Happy       Expression = "happy"
	Laughing    Expression = "laughing"
	Excited     Expression = "excited"
	Surprised   Expression = "surprised"
	Curious     Expression = "curious"
	Confused    Expression = "confused"
	Thinking    Expression = "thinking"
	Proud       Expression = "proud"
	Shy         Expression = "shy"
	Sad         Expression = "sad"
	Determined  Expression = "determined"
	Unimpressed Expression = "unimpressed"
	Suspicious  Expression = "suspicious"
	Sleepy      Expression = "sleepy"
	Love        Expression = "love"
	Wink        Expression = "wink"
)

// Expressions lists every expression in menu order.
var Expressions = []Expression{Neutral, Attentive, Happy, Laughing, Excited, Surprised, Curious, Confused,
	Thinking, Proud, Shy, Sad, Determined, Unimpressed, Suspicious, Sleepy, Love, Wink}

// Gesture is a short movement Orb plays once.
type Gesture string

const (
	Nod        Gesture = "nod"
	Shake      Gesture = "shake"
	Bounce     Gesture = "bounce"
	Tilt       Gesture = "tilt"
	Spin       Gesture = "spin"
	Wiggle     Gesture = "wiggle"
	Hop        Gesture = "hop"
	Pulse      Gesture = "pulse"
	LookAround Gesture = "look-around"
	Blink      Gesture = "blink"
)

// Swatches are the colors Settings offers besides Orb's own yellow; any
// #RRGGBB is valid, these are the curated ones.
var Swatches = []string{"#3B93F0", "#5CC8FF", "#7C5CFF", "#22B07D", "#FF6B5A", "#F25C78", "#3A3A3C"}

// Gestures lists every gesture in menu order.
var Gestures = []Gesture{Nod, Shake, Bounce, Tilt, Spin, Wiggle, Hop, Pulse, LookAround, Blink}

// Style is the design profile. The zero value is Orb's default look.
type Style struct {
	Material Material `json:"material,omitempty"`
	// Color is the awake color as #RRGGBB; empty is Sunbeam yellow.
	Color string `json:"color,omitempty"`
	Eyes  Eyes   `json:"eyes,omitempty"`
	// Mood is the resting expression between moments.
	Mood Expression `json:"mood,omitempty"`
	// Liveliness is how much the Orb moves on its own (gaze, blinks,
	// breathing), 0 to 100; Reactivity how strongly its surface answers
	// sound, 0 to 100. Zero means the default.
	Liveliness int `json:"liveliness,omitempty"`
	Reactivity int `json:"reactivity,omitempty"`
}

const (
	// DefaultLiveliness and DefaultReactivity are used when a style leaves
	// them unset.
	DefaultLiveliness = 60
	DefaultReactivity = 60
)

// ErrInvalid is a value the profile does not take; its text names it.
var ErrInvalid = errors.New("invalid orb style")

// Resolved fills the defaults: ceramic, capsule eyes, neutral, the default
// liveliness and reactivity.
func (s Style) Resolved() Style {
	if s.Material == "" {
		s.Material = Ceramic
	}
	if s.Eyes == "" {
		s.Eyes = Capsule
	}
	if s.Mood == "" {
		s.Mood = Neutral
	}
	if s.Liveliness == 0 {
		s.Liveliness = DefaultLiveliness
	}
	if s.Reactivity == 0 {
		s.Reactivity = DefaultReactivity
	}
	return s
}

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Check reports the first value a style does not take.
func (s Style) Check() error {
	if s.Material != "" && !slices.Contains(Materials, s.Material) {
		return fmt.Errorf("%w: material is one of %s", ErrInvalid, join(Materials))
	}
	if s.Eyes != "" && !slices.Contains(EyeStyles, s.Eyes) {
		return fmt.Errorf("%w: eyes are one of %s", ErrInvalid, join(EyeStyles))
	}
	if s.Mood != "" && !slices.Contains(Expressions, s.Mood) {
		return fmt.Errorf("%w: mood is one of %s", ErrInvalid, join(Expressions))
	}
	if s.Color != "" && !hexColor.MatchString(s.Color) {
		return fmt.Errorf("%w: color is #RRGGBB", ErrInvalid)
	}
	if s.Liveliness < 0 || s.Liveliness > 100 || s.Reactivity < 0 || s.Reactivity > 100 {
		return fmt.Errorf("%w: liveliness and reactivity run from 0 to 100", ErrInvalid)
	}
	return nil
}

// Patch is a change to a style: nil leaves a field as it is. Color "" or
// "default" goes back to Sunbeam yellow.
type Patch struct {
	Material   *string `json:"material,omitempty"`
	Color      *string `json:"color,omitempty"`
	Eyes       *string `json:"eyes,omitempty"`
	Mood       *string `json:"mood,omitempty"`
	Liveliness *int    `json:"liveliness,omitempty"`
	Reactivity *int    `json:"reactivity,omitempty"`
}

// Apply returns the style with the patch applied, or the first value it
// does not take; the style is unchanged then.
func (s Style) Apply(p Patch) (Style, error) {
	next := s
	if p.Material != nil {
		next.Material = Material(strings.ToLower(strings.TrimSpace(*p.Material)))
	}
	if p.Color != nil {
		c := strings.TrimSpace(*p.Color)
		if strings.EqualFold(c, "default") {
			c = ""
		}
		if c != "" && !strings.HasPrefix(c, "#") {
			c = "#" + c
		}
		next.Color = strings.ToUpper(c)
	}
	if p.Eyes != nil {
		next.Eyes = Eyes(strings.ToLower(strings.TrimSpace(*p.Eyes)))
	}
	if p.Mood != nil {
		next.Mood = Expression(strings.ToLower(strings.TrimSpace(*p.Mood)))
	}
	if p.Liveliness != nil {
		next.Liveliness = *p.Liveliness
	}
	if p.Reactivity != nil {
		next.Reactivity = *p.Reactivity
	}
	if err := next.Check(); err != nil {
		return s, err
	}
	return next, nil
}

func join[T ~string](list []T) string {
	parts := make([]string, len(list))
	for i, v := range list {
		parts[i] = string(v)
	}
	return strings.Join(parts, ", ")
}

// Names returns a list's values as strings, for a tool's enum.
func Names[T ~string](list []T) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = string(v)
	}
	return out
}
