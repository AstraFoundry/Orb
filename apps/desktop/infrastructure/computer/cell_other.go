//go:build !linux && (!darwin || !cgo)

package computer

import (
	"context"
	"image"
)

func readCellWords(context.Context, []byte, image.Point) []cellWord { return nil }
