// Package copy holds every user-facing string of Orb's interface, in English
// and Simplified Chinese. Views never embed text: they ask the catalog of
// the current language for a key.
package copy

import (
	"fmt"
	"strings"
)

// Key names one message.
type Key string

// Lang is a catalog language tag.
type Lang string

const (
	English Lang = "en"
	Chinese Lang = "zh-Hans"
)

// Catalog is the messages of one language.
type Catalog struct {
	Lang Lang
	m    map[Key]string
}

// For returns the catalog of a language, English when unknown.
func For(lang string) Catalog {
	if strings.HasPrefix(lang, "zh") {
		return Catalog{Lang: Chinese, m: zh}
	}
	return Catalog{Lang: English, m: en}
}

// Text returns the message for key, or the English one, or the key itself.
func (c Catalog) Text(key Key) string {
	if s, ok := c.m[key]; ok {
		return s
	}
	if s, ok := en[key]; ok {
		return s
	}
	return string(key)
}

// Format returns the message for key with fmt verbs filled in.
func (c Catalog) Format(key Key, args ...any) string {
	return fmt.Sprintf(c.Text(key), args...)
}

// Zh reports whether the catalog is Chinese.
func (c Catalog) Zh() bool { return c.Lang == Chinese }
