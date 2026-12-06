package audio

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

// Decode reads a mono or multi-channel WAV (PCM 16-bit or float32) or
// AIFF/AIFF-C (16-bit twos, sowt, or NONE) file into mono float32 in −1..1.
func Decode(path string) ([]float32, int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, fmt.Errorf("read audio: %w", err)
	}
	if len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WAVE" {
		return decodeWAV(b)
	}
	if len(b) >= 12 && string(b[0:4]) == "FORM" && (string(b[8:12]) == "AIFF" || string(b[8:12]) == "AIFC") {
		return decodeAIFF(b)
	}
	return nil, 0, fmt.Errorf("audio file is not WAV or AIFF")
}

func decodeWAV(b []byte) ([]float32, int, error) {
	var rate, channels, bits, format int
	var data []byte
	i := 12
	for i+8 <= len(b) {
		id := string(b[i : i+4])
		n := int(binary.LittleEndian.Uint32(b[i+4 : i+8]))
		i += 8
		if n < 0 || i+n > len(b) {
			return nil, 0, fmt.Errorf("wav chunk %s overruns the file", id)
		}
		body := b[i : i+n]
		switch id {
		case "fmt ":
			if len(body) < 16 {
				return nil, 0, fmt.Errorf("wav fmt chunk is short")
			}
			format = int(binary.LittleEndian.Uint16(body[0:2]))
			channels = int(binary.LittleEndian.Uint16(body[2:4]))
			rate = int(binary.LittleEndian.Uint32(body[4:8]))
			bits = int(binary.LittleEndian.Uint16(body[14:16]))
		case "data":
			data = body
		}
		i += n + (n & 1)
	}
	if rate <= 0 || channels <= 0 || data == nil {
		return nil, 0, fmt.Errorf("wav is missing fmt or data")
	}
	switch {
	case format == 1 && bits == 16:
		return pcm16(data, channels, binary.LittleEndian), rate, nil
	case format == 3 && bits == 32:
		return pcm32f(data, channels), rate, nil
	default:
		return nil, 0, fmt.Errorf("wav format %d bits %d is not supported", format, bits)
	}
}

func decodeAIFF(b []byte) ([]float32, int, error) {
	var rate, channels, bits int
	comp := "twos"
	var data []byte
	i := 12
	for i+8 <= len(b) {
		id := string(b[i : i+4])
		n := int(binary.BigEndian.Uint32(b[i+4 : i+8]))
		i += 8
		if n < 0 || i+n > len(b) {
			return nil, 0, fmt.Errorf("aiff chunk %s overruns the file", id)
		}
		body := b[i : i+n]
		switch id {
		case "COMM":
			if len(body) < 18 {
				return nil, 0, fmt.Errorf("aiff COMM chunk is short")
			}
			channels = int(binary.BigEndian.Uint16(body[0:2]))
			bits = int(binary.BigEndian.Uint16(body[6:8]))
			rate = int(math.Round(ext80(body[8:18])))
			if len(body) >= 22 {
				comp = string(body[18:22])
			}
		case "SSND":
			if len(body) < 8 {
				return nil, 0, fmt.Errorf("aiff SSND chunk is short")
			}
			offset := int(binary.BigEndian.Uint32(body[0:4]))
			if 8+offset > len(body) {
				return nil, 0, fmt.Errorf("aiff SSND offset overruns the chunk")
			}
			data = body[8+offset:]
		}
		i += n + (n & 1)
	}
	if rate <= 0 || channels <= 0 || data == nil {
		return nil, 0, fmt.Errorf("aiff is missing COMM or SSND")
	}
	if bits != 16 {
		return nil, 0, fmt.Errorf("aiff %d-bit audio is not supported", bits)
	}
	var order binary.ByteOrder = binary.BigEndian
	if comp == "sowt" {
		order = binary.LittleEndian
	}
	return pcm16(data, channels, order), rate, nil
}

func pcm16(data []byte, channels int, order binary.ByteOrder) []float32 {
	frames := len(data) / (2 * channels)
	out := make([]float32, frames)
	for i := 0; i < frames; i++ {
		var sum float64
		for c := 0; c < channels; c++ {
			off := (i*channels + c) * 2
			if off+2 > len(data) {
				break
			}
			sum += float64(int16(order.Uint16(data[off:off+2]))) / 32768
		}
		out[i] = float32(sum / float64(channels))
	}
	return out
}

func pcm32f(data []byte, channels int) []float32 {
	frames := len(data) / (4 * channels)
	out := make([]float32, frames)
	for i := 0; i < frames; i++ {
		var sum float64
		for c := 0; c < channels; c++ {
			off := (i*channels + c) * 4
			if off+4 > len(data) {
				break
			}
			sum += float64(math.Float32frombits(binary.LittleEndian.Uint32(data[off : off+4])))
		}
		out[i] = float32(sum / float64(channels))
	}
	return out
}

// ext80 decodes an Apple 80-bit extended float, used by AIFF sample rates.
func ext80(b []byte) float64 {
	if len(b) < 10 {
		return 0
	}
	exp := int(b[0]&0x7f)<<8 | int(b[1])
	mant := binary.BigEndian.Uint64(b[2:10])
	if exp == 0 && mant == 0 {
		return 0
	}
	sign := 1.0
	if b[0]&0x80 != 0 {
		sign = -1
	}
	return sign * float64(mant) * math.Pow(2, float64(exp-16383-63))
}
