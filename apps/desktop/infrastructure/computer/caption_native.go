//go:build !linux

package computer

import "image"

// Vision accepts the original JPEG and returns boxes in its coordinate system.
func prepareCaption(data []byte, size image.Point) ([]byte, image.Point) {
	return data, size
}
