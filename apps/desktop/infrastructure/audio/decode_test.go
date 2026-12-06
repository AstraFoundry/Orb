package audio

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeWAVAndAIFF(t *testing.T) {
	dir := t.TempDir()
	wav := filepath.Join(dir, "t.wav")
	if err := os.WriteFile(wav, wavPCM16(16000, []int16{0, 16384, -16384}), 0o644); err != nil {
		t.Fatal(err)
	}
	samples, rate, err := Decode(wav)
	if err != nil {
		t.Fatal(err)
	}
	if rate != 16000 || len(samples) != 3 {
		t.Fatalf("wav rate %d len %d", rate, len(samples))
	}
	if math.Abs(float64(samples[1])-0.5) > 0.001 || math.Abs(float64(samples[2])+0.5) > 0.001 {
		t.Fatalf("wav samples %v", samples)
	}

	aiff := filepath.Join(dir, "t.aiff")
	if err := os.WriteFile(aiff, aiffPCM16(44100, []int16{16384}), 0o644); err != nil {
		t.Fatal(err)
	}
	samples, rate, err = Decode(aiff)
	if err != nil {
		t.Fatal(err)
	}
	if rate != 44100 || len(samples) != 1 {
		t.Fatalf("aiff rate %d len %d", rate, len(samples))
	}
	if math.Abs(float64(samples[0])-0.5) > 0.001 {
		t.Fatalf("aiff sample %f", samples[0])
	}
}

func TestExt80SampleRate(t *testing.T) {
	// say on this Mac writes 22050 as this 80-bit extended value.
	b := []byte{0x40, 0x0D, 0xAC, 0x44, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	if math.Abs(ext80(b)-22050) > 0.01 {
		t.Fatalf("22050 decoded as %f", ext80(b))
	}
	// 44100 is the same mantissa with the exponent one higher.
	b[1] = 0x0E
	if math.Abs(ext80(b)-44100) > 0.01 {
		t.Fatalf("44100 decoded as %f", ext80(b))
	}
}

func wavPCM16(rate int, samples []int16) []byte {
	data := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(s))
	}
	fmtChunk := make([]byte, 16)
	binary.LittleEndian.PutUint16(fmtChunk[0:], 1)
	binary.LittleEndian.PutUint16(fmtChunk[2:], 1)
	binary.LittleEndian.PutUint32(fmtChunk[4:], uint32(rate))
	binary.LittleEndian.PutUint32(fmtChunk[8:], uint32(rate*2))
	binary.LittleEndian.PutUint16(fmtChunk[12:], 2)
	binary.LittleEndian.PutUint16(fmtChunk[14:], 16)
	body := append(chunk("fmt ", fmtChunk), chunk("data", data)...)
	out := append([]byte("RIFF"), 0, 0, 0, 0)
	out = append(out, []byte("WAVE")...)
	out = append(out, body...)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out
}

func aiffPCM16(rate int, samples []int16) []byte {
	comm := make([]byte, 22)
	binary.BigEndian.PutUint16(comm[0:], 1)
	binary.BigEndian.PutUint32(comm[2:], uint32(len(samples)))
	binary.BigEndian.PutUint16(comm[6:], 16)
	putExt80(comm[8:18], float64(rate))
	copy(comm[18:22], []byte("twos"))
	ssnd := make([]byte, 8+len(samples)*2)
	for i, s := range samples {
		binary.BigEndian.PutUint16(ssnd[8+i*2:], uint16(s))
	}
	body := append(chunkBE("COMM", comm), chunkBE("SSND", ssnd)...)
	out := append([]byte("FORM"), 0, 0, 0, 0)
	out = append(out, []byte("AIFC")...)
	out = append(out, body...)
	binary.BigEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out
}

func chunk(id string, body []byte) []byte {
	h := []byte(id)
	n := make([]byte, 4)
	binary.LittleEndian.PutUint32(n, uint32(len(body)))
	out := append(h, n...)
	out = append(out, body...)
	if len(body)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

func chunkBE(id string, body []byte) []byte {
	h := []byte(id)
	n := make([]byte, 4)
	binary.BigEndian.PutUint32(n, uint32(len(body)))
	out := append(h, n...)
	out = append(out, body...)
	if len(body)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

func putExt80(b []byte, v float64) {
	// Enough for the integer rates we write in tests.
	exp := 16383
	mant := uint64(0)
	if v != 0 {
		e := math.Floor(math.Log2(v))
		exp = int(e) + 16383
		mant = uint64(v/math.Pow(2, e)*math.Pow(2, 63) + 0.5)
	}
	b[0] = byte(exp >> 8)
	b[1] = byte(exp)
	binary.BigEndian.PutUint64(b[2:], mant)
}
