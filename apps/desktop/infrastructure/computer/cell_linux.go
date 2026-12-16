package computer

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
)

// Linux desktop evaluations use the local OCR executable in the isolated
// display. The image stays on stdin and the program takes no model input.
func readCellWords(ctx context.Context, data []byte, _ image.Point) []cellWord {
	if display := os.Getenv("ORB_TEST_DISPLAY"); display == "" || os.Getenv("DISPLAY") != display {
		return nil
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/tesseract", "stdin", "stdout", "--psm", "11", "tsv")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil || len(out) > 1<<20 {
		return nil
	}
	var words []cellWord
	for line := range strings.SplitSeq(string(out), "\n") {
		if !strings.HasPrefix(line, "5\t") {
			continue
		}
		f := strings.SplitN(line, "\t", 12)
		if len(f) != 12 {
			return nil
		}
		var rect [4]int
		for i := range rect {
			rect[i], err = strconv.Atoi(f[6+i])
			if err != nil {
				return nil
			}
		}
		score, err := strconv.ParseFloat(f[10], 64)
		if err != nil {
			return nil
		}
		words = append(words, cellWord{f[11], score / 100, rect[0], rect[1], rect[2], rect[3]})
	}
	return words
}

// Desktop text can be under ten pixels high after preview scaling.
// Supply a larger luminance plane to Tesseract for ink. Never change
// the samples or acceptance criteria used for physical grid input.
func prepareCaption(data []byte, size image.Point) ([]byte, image.Point) {
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || src.Bounds().Size() != size || size.X > 1280 || size.Y > 1280 {
		return nil, image.Point{}
	}
	dst := image.NewGray(image.Rectangle{Max: size.Mul(2)})
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if encoder.Encode(&buf, dst) != nil {
		return nil, image.Point{}
	}
	return buf.Bytes(), dst.Bounds().Size()
}
