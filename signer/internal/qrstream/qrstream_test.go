package qrstream

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden vectors")

func TestBase45RFC9285(t *testing.T) {
	for _, c := range []struct{ raw, enc string }{
		{"AB", "BB8"},
		{"Hello!!", "%69 VD92EX0"},
		{"base-45", "UJCLQE7W581"},
		{"ietf!", "QED8WEX0"},
		{"", ""},
	} {
		if got := base45Encode([]byte(c.raw)); got != c.enc {
			t.Errorf("encode %q = %q, want %q", c.raw, got, c.enc)
		}
		got, err := base45Decode(c.enc)
		if err != nil || string(got) != c.raw {
			t.Errorf("decode %q = %q, %v", c.enc, got, err)
		}
	}
	for _, bad := range []string{"GGW", "A", "ABCD", "ab", "GG"} {
		if _, err := base45Decode(bad); err == nil {
			t.Errorf("decoded invalid %q", bad)
		}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for n := range 64 {
		raw := make([]byte, n)
		for i := range raw {
			raw[i] = byte(r.Uint32())
		}
		got, err := base45Decode(base45Encode(raw))
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("round trip of %d bytes failed", n)
		}
	}
}

func randomPayload(r *rand.Rand, n int) []byte {
	// Incompressible, so the block count is predictable.
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// receive feeds frames from enc to a decoder, dropping each with
// probability loss, until done or limit frames have been sent.
func receive(t *testing.T, enc *Encoder, r *rand.Rand, loss float64, limit int) ([]byte, int) {
	t.Helper()
	dec := NewDecoder(1 << 20)
	for sent := 1; sent <= limit; sent++ {
		f := enc.Next()
		if r.Float64() < loss {
			continue
		}
		p, err := dec.Add(f)
		if err != nil {
			t.Fatalf("frame %d: %v", sent, err)
		}
		if p.Done {
			return dec.Payload(), sent
		}
	}
	t.Fatalf("not done after %d frames of %d blocks", limit, enc.Blocks())
	return nil, 0
}

func TestRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for _, c := range []struct {
		size, block int
		loss        float64
	}{
		{1, 0, 0}, {199, 0, 0}, {5000, 0, 0}, {5000, 0, 0.3}, {30000, 0, 0.2},
		{30000, 500, 0.5}, {80000, 0, 0.1},
	} {
		payload := randomPayload(r, c.size)
		enc, err := NewEncoder(payload, c.block)
		if err != nil {
			t.Fatal(err)
		}
		got, sent := receive(t, enc, r, c.loss, 20*enc.Blocks()+50)
		if !bytes.Equal(got, payload) {
			t.Fatalf("%d bytes at loss %.1f: payload differs", c.size, c.loss)
		}
		t.Logf("%6d bytes, %4d blocks, loss %.1f: done after %d frames sent", c.size, enc.Blocks(), c.loss, sent)
		if c.loss == 0 && sent != enc.Blocks() {
			t.Fatalf("lossless channel took %d frames for %d blocks", sent, enc.Blocks())
		}
	}
}

// TestOverhead keeps the code efficient: averaged over many runs, frames
// received beyond the block count must stay small.
func TestOverhead(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	const runs = 40
	for _, size := range []int{2000, 20000, 80000} {
		for _, loss := range []float64{0.1, 0.33, 0.6} {
			total, blocks := 0, 0
			for range runs {
				enc, _ := NewEncoder(randomPayload(r, size), 0)
				dec := NewDecoder(1 << 20)
				received := 0
				for {
					f := enc.Next()
					// Lose part of the in-order pass, then nothing: the
					// mixed frames alone must fill the gaps.
					if int(enc.seq) <= enc.Blocks() && r.Float64() < loss {
						continue
					}
					received++
					if p, _ := dec.Add(f); p.Done {
						break
					}
				}
				total += received
				blocks += enc.Blocks()
			}
			overhead := float64(total)/float64(blocks) - 1
			t.Logf("%3d blocks, in-order loss %.0f%%: average overhead %.1f%%", blocks/runs, loss*100, overhead*100)
			if overhead > 0.25 {
				t.Errorf("average overhead %.1f%% is too high", overhead*100)
			}
		}
	}
}

func TestShuffledAndRepeated(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	payload := randomPayload(r, 4000)
	enc, _ := NewEncoder(payload, 0)
	var frames []string
	for range 3 * enc.Blocks() {
		frames = append(frames, enc.Next())
	}
	r.Shuffle(len(frames), func(i, j int) { frames[i], frames[j] = frames[j], frames[i] })
	dec := NewDecoder(1 << 20)
	for _, f := range frames {
		// Cameras read the same code many times over.
		dec.Add(f)
		p, err := dec.Add(f)
		if err != nil {
			t.Fatal(err)
		}
		if p.Done {
			break
		}
	}
	if !bytes.Equal(dec.Payload(), payload) {
		t.Fatal("payload differs")
	}
}

func TestNewStreamStartsOver(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	first, _ := NewEncoder(randomPayload(r, 3000), 0)
	second := randomPayload(r, 3000)
	enc, _ := NewEncoder(second, 0)
	dec := NewDecoder(1 << 20)
	for range 5 {
		dec.Add(first.Next())
	}
	if p := dec.Progress(); p.Known != 5 {
		t.Fatalf("known %d", p.Known)
	}
	for {
		p, err := dec.Add(enc.Next())
		if err != nil {
			t.Fatal(err)
		}
		if p.Done {
			break
		}
	}
	if !bytes.Equal(dec.Payload(), second) {
		t.Fatal("payload differs")
	}
}

func TestRejects(t *testing.T) {
	enc, _ := NewEncoder([]byte(strings.Repeat("lute ", 200)), 0)
	good := enc.Next()
	dec := NewDecoder(1 << 20)

	if _, err := dec.Add("https://example.com"); !errors.Is(err, ErrNotFrame) {
		t.Errorf("foreign code: %v", err)
	}
	// One character changed: base45 still decodes, the CRC does not match.
	i := len(Prefix) + 10
	swap := byte('0')
	if good[i] == '0' {
		swap = '1'
	}
	damaged := good[:i] + string(swap) + good[i+1:]
	if _, err := dec.Add(damaged); !errors.Is(err, ErrBadFrame) {
		t.Errorf("damaged code: %v", err)
	}
	if _, err := dec.Add(good[:len(good)-3]); !errors.Is(err, ErrBadFrame) {
		t.Errorf("truncated code: %v", err)
	}
	// Scanners may hand back lower case and a newline.
	if _, err := dec.Add(strings.ToLower(good) + "\n"); err != nil {
		t.Errorf("lower case: %v", err)
	}
	// A length so large that the block count wrapped to 0 in 32 bits,
	// which then divided by zero: one code crashed the app.
	huge := (&frame{stream: 7, length: 0xFFFFFFFF, block: 2048, data: make([]byte, 2048)}).encode()
	if _, err := NewDecoder(1 << 20).Add(huge); !errors.Is(err, ErrBadFrame) {
		t.Errorf("huge length: %v", err)
	}
}

// The message must be the DEFLATE stream and nothing after it, as the
// wallet's decoder (js/src/qr.ts) requires: the two must agree on which
// streams hold a payload.
func TestBytesAfterTheStream(t *testing.T) {
	message := append(Compress([]byte(strings.Repeat("lute ", 200))), 1, 2, 3, 4, 5)
	enc, err := newEncoder(7, message, 0)
	if err != nil {
		t.Fatal(err)
	}
	dec := NewDecoder(1 << 20)
	for range enc.Blocks() {
		_, err = dec.Add(enc.Next())
	}
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("got %v", err)
	}
	if dec.Progress().Done || dec.Payload() != nil {
		t.Fatal("kept a payload with bytes after its stream")
	}
}

func TestPayloadLimit(t *testing.T) {
	// Compresses to almost nothing: the limit is on the inflated size.
	enc, _ := NewEncoder(bytes.Repeat([]byte{0}, 100000), 0)
	dec := NewDecoder(99999)
	var err error
	for range enc.Blocks() {
		_, err = dec.Add(enc.Next())
	}
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	if dec.Progress().Done || dec.Payload() != nil {
		t.Fatal("kept a payload over the limit")
	}
}

func TestEncoderLimits(t *testing.T) {
	if _, err := NewEncoder([]byte("x"), MaxBlock+1); err == nil {
		t.Error("accepted a block over the limit")
	}
	if _, err := newEncoder(1, make([]byte, MaxBlocks+1), 1); err == nil {
		t.Error("accepted too many blocks")
	}
}

// vector is a fixed stream that Lute's twin must reproduce frame for frame
// from the same message, and decode back to the same payload.
type vector struct {
	Name    string   `json:"name"`
	Stream  uint32   `json:"stream"`
	Block   int      `json:"block"`
	Payload string   `json:"payload"` // base64
	Message string   `json:"message"` // base64 of the compressed payload
	Mixes   [][]int  `json:"mixes"`   // the blocks each frame carries
	Frames  []string `json:"frames"`
}

// makeVector builds a vector. DEFLATE output differs between Go versions
// while staying valid, and the vectors pin the frames, not one compressor:
// a message already in the golden file is kept, as long as it still
// inflates to the payload.
func makeVector(t *testing.T, old map[string]vector, name string, stream uint32, block int, payload []byte) vector {
	t.Helper()
	message := Compress(payload)
	if o, ok := old[name]; ok {
		kept, _ := base64.StdEncoding.DecodeString(o.Message)
		inflated, err := io.ReadAll(flate.NewReader(bytes.NewReader(kept)))
		if err != nil || !bytes.Equal(inflated, payload) {
			t.Fatalf("%s: the golden message does not inflate to the payload", name)
		}
		message = kept
	}
	enc, err := newEncoder(stream, message, block)
	if err != nil {
		t.Fatal(err)
	}
	v := vector{Name: name, Stream: stream, Block: block,
		Payload: base64.StdEncoding.EncodeToString(payload),
		Message: base64.StdEncoding.EncodeToString(message)}
	for seq := range uint32(enc.Blocks() + 12) {
		v.Mixes = append(v.Mixes, mix(stream, seq, enc.Blocks()))
		v.Frames = append(v.Frames, enc.Next())
	}
	return v
}

// TestGoldenVectors pins the wire format. To regenerate after an intended
// change: ./go.sh test ./internal/qrstream/ -update. The npm package's tests
// (js/test.sh) read the result from here.
func TestGoldenVectors(t *testing.T) {
	signed, err := os.ReadFile(filepath.Join("..", "interop", "testdata", "request.signed.json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "vectors.json")
	old := map[string]vector{}
	if raw, err := os.ReadFile(path); err == nil {
		var list []vector
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		for _, v := range list {
			old[v.Name] = v
		}
	}
	vectors := []vector{
		makeVector(t, old, "one block", 0x01020304, 200, []byte(`{"format":"lute-airgap/txns","v":1}`)),
		makeVector(t, old, "signed request", 0xDEADBEEF, 200, signed),
		makeVector(t, old, "small blocks", 0xFFFFFFFF, 37, signed),
	}
	got, err := json.MarshalIndent(vectors, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("vectors differ from testdata/vectors.json; if intended, run with -update and refresh Lute's copy")
	}
	// And each decodes, from its mixed frames alone.
	for _, v := range vectors {
		dec := NewDecoder(1 << 20)
		k := len(v.Frames) - 12
		for _, f := range v.Frames[k:] {
			dec.Add(f)
		}
		for _, f := range v.Frames[:k] {
			if p, _ := dec.Add(f); p.Done {
				break
			}
		}
		want, _ := base64.StdEncoding.DecodeString(v.Payload)
		if !bytes.Equal(dec.Payload(), want) {
			t.Fatalf("%s: does not decode", v.Name)
		}
	}
}
