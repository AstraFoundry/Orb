package editorial

import "embed"

// Original editorial artwork shared by the preview and the publisher.
// Only an exact, relevant motif can be selected. There is no generic cover.
//
//go:embed art/*.png
var art embed.FS

func Motif(name string) ([]byte, error) {
	switch name {
	case "cache", "git", "voice":
		return art.ReadFile("art/" + name + ".png")
	default:
		return nil, ErrInvalid
	}
}
