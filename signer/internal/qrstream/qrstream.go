// Package qrstream moves a payload as an endless loop of QR codes that a
// camera can join in at any point: a fountain code, so any big enough set of
// frames rebuilds the payload, whichever ones were missed.
//
// The scheme is specified in technical/file-format.md and implemented again
// in the npm package (js/src/qr.ts), whose tests read the golden vectors in
// testdata/ to keep the two in step. In outline:
//
//   - The payload is compressed with raw DEFLATE into the message.
//   - The message is cut into K blocks of B bytes, the last zero-padded.
//   - Frame seq < K carries block seq. Frame seq >= K carries the XOR of a
//     pseudo-random half of the blocks, chosen from (stream id, seq) alone,
//     so the receiver can work out which (a random linear fountain). The
//     receiver solves for the blocks by Gaussian elimination, and needs
//     only a frame or two beyond K, whichever frames it missed.
//   - Each frame is a binary header, the block, and a CRC-32, written as
//     "LA1:" followed by base45 (RFC 9285), which QR encodes in
//     alphanumeric mode and every scanner returns as plain text.
//
// Every frame is checked before it is used, sizes are capped before anything
// is allocated, and the rebuilt message must match the CRC-32 its frames
// carry and inflate within a caller's limit, with no bytes after the end of
// the DEFLATE stream. None of that makes the payload
// trustworthy: it is checked again by whatever reads it, as a file would be.
package qrstream

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math/bits"
	"strings"
)

// Prefix starts every frame. The digit is the version of this scheme.
const Prefix = "LA1:"

const (
	headerLen = 18 // stream u32, seq u32, length u32, block u16, crc u32
	trailLen  = 4  // crc32 of header and block
	// MaxBlock is the largest block a frame may carry.
	MaxBlock = 2048
	// MaxBlocks caps K, so a frame cannot make the receiver allocate much:
	// solving keeps up to K rows of K bits and a block each. Payloads that
	// need more are sent as files.
	MaxBlocks = 4096
	// DefaultBlock suits a phone screen read by a laptop camera.
	DefaultBlock = 200
)

// Frame is one decoded QR code.
type frame struct {
	stream, seq, length uint32
	block               uint16
	crc                 uint32
	data                []byte
}

// blocks is K, the number of blocks in the message. In 64 bits: a length
// near 2^32 would wrap in 32 and give 0, which passes the cap.
func (f *frame) blocks() int {
	return int((uint64(f.length) + uint64(f.block) - 1) / uint64(f.block))
}

func (f *frame) encode() string {
	buf := make([]byte, headerLen, headerLen+len(f.data)+trailLen)
	binary.BigEndian.PutUint32(buf[0:], f.stream)
	binary.BigEndian.PutUint32(buf[4:], f.seq)
	binary.BigEndian.PutUint32(buf[8:], f.length)
	binary.BigEndian.PutUint16(buf[12:], f.block)
	binary.BigEndian.PutUint32(buf[14:], f.crc)
	buf = append(buf, f.data...)
	buf = binary.BigEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf))
	return Prefix + base45Encode(buf)
}

var (
	// ErrNotFrame is returned for a QR code that is not one of ours.
	ErrNotFrame = errors.New("not a Lute Airgap QR code")
	// ErrBadFrame is returned for one of ours that was misread or damaged.
	ErrBadFrame = errors.New("damaged QR code")
)

func parseFrame(text string) (*frame, error) {
	// Scanners may add a newline, and may return lower case for
	// alphanumeric data; base45 has no lower-case letters.
	text = strings.ToUpper(strings.TrimSpace(text))
	if !strings.HasPrefix(text, Prefix) {
		return nil, ErrNotFrame
	}
	raw, err := base45Decode(text[len(Prefix):])
	if err != nil || len(raw) < headerLen+1+trailLen {
		return nil, ErrBadFrame
	}
	body, trail := raw[:len(raw)-trailLen], raw[len(raw)-trailLen:]
	if crc32.ChecksumIEEE(body) != binary.BigEndian.Uint32(trail) {
		return nil, ErrBadFrame
	}
	f := &frame{
		stream: binary.BigEndian.Uint32(body[0:]),
		seq:    binary.BigEndian.Uint32(body[4:]),
		length: binary.BigEndian.Uint32(body[8:]),
		block:  binary.BigEndian.Uint16(body[12:]),
		crc:    binary.BigEndian.Uint32(body[14:]),
		data:   body[headerLen:],
	}
	if f.block == 0 || f.block > MaxBlock || int(f.block) != len(f.data) || f.length == 0 || f.blocks() > MaxBlocks {
		return nil, ErrBadFrame
	}
	return f, nil
}

// rng is the generator both ends use to agree on which blocks a frame mixes.
// It is a splitmix-style 32-bit generator; the TypeScript twin uses the same
// arithmetic with Math.imul and >>> 0.
type rng struct{ state uint32 }

func newRNG(stream, seq uint32) *rng { return &rng{stream ^ (seq * 0x85EBCA6B)} }

func (r *rng) next() uint32 {
	r.state += 0x9E3779B9
	z := r.state
	z = (z ^ (z >> 16)) * 0x21F0AAAD
	z = (z ^ (z >> 15)) * 0x735A2D97
	return z ^ (z >> 15)
}

// mix returns the blocks frame seq carries, in increasing order. Frames
// before k carry one block each. Every later frame carries each block with
// even odds, from successive 32-bit draws, least significant bit first: a
// random linear fountain, which any k independent frames solve, so that
// little beyond k frames are needed whichever were missed. A draw that picks
// no block at all carries block seq mod k instead.
func mix(stream, seq uint32, k int) []int {
	if int64(seq) < int64(k) {
		return []int{int(seq)}
	}
	r := newRNG(stream, seq)
	var out []int
	for w := 0; w*32 < k; w++ {
		x := r.next()
		for b := 0; b < 32 && w*32+b < k; b++ {
			if x>>b&1 == 1 {
				out = append(out, w*32+b)
			}
		}
	}
	if len(out) == 0 {
		out = append(out, int(seq%uint32(k)))
	}
	return out
}

// Encoder makes the frames for one payload, for as long as they are wanted.
type Encoder struct {
	stream  uint32
	seq     uint32
	message []byte
	block   int
	k       int
	crc     uint32
}

// Compress is the raw DEFLATE of payload, as the message of a stream.
func Compress(payload []byte) []byte {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.BestCompression)
	w.Write(payload)
	w.Close()
	return buf.Bytes()
}

// NewEncoder returns an encoder for payload, cut into blocks of block bytes
// once compressed; 0 means DefaultBlock.
func NewEncoder(payload []byte, block int) (*Encoder, error) {
	var id [4]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	return newEncoder(binary.BigEndian.Uint32(id[:]), Compress(payload), block)
}

func newEncoder(stream uint32, message []byte, block int) (*Encoder, error) {
	if block == 0 {
		block = DefaultBlock
	}
	if block < 1 || block > MaxBlock {
		return nil, errors.New("qrstream: block size out of range")
	}
	// A message shorter than a block fits a smaller code, easier to read.
	block = max(min(block, len(message)), 1)
	k := (len(message) + block - 1) / block
	if len(message) == 0 || k > MaxBlocks {
		return nil, errors.New("qrstream: payload too large to send as QR codes")
	}
	return &Encoder{stream: stream, message: message, block: block, k: k, crc: crc32.ChecksumIEEE(message)}, nil
}

// Blocks is how many frames are needed at the very least.
func (e *Encoder) Blocks() int { return e.k }

// Next returns the next frame. The first Blocks frames carry the message in
// order; after them every frame mixes several blocks.
func (e *Encoder) Next() string {
	seq := e.seq
	e.seq++
	data := make([]byte, e.block)
	for _, b := range mix(e.stream, seq, e.k) {
		start := b * e.block
		end := min(start+e.block, len(e.message))
		for i, c := range e.message[start:end] {
			data[i] ^= c
		}
	}
	f := frame{stream: e.stream, seq: seq, length: uint32(len(e.message)), block: uint16(e.block), crc: e.crc, data: data}
	return f.encode()
}

// Progress is how far a Decoder has got.
type Progress struct {
	// Known counts the independent frames in so far, and Blocks how many
	// are needed: the payload is rebuilt when they are equal.
	Known, Blocks int
	Done          bool
}

// row is a received frame, reduced: the blocks it is the XOR of, as a bit
// set, and that XOR.
type row struct {
	bits []uint64
	data []byte
}

func (r *row) has(b int) bool { return r.bits[b/64]>>(b%64)&1 == 1 }

func (r *row) xor(o *row) {
	for i := range r.bits {
		r.bits[i] ^= o.bits[i]
	}
	xor(r.data, o.data)
}

// Decoder rebuilds a payload from frames in any order. A frame from another
// stream, as when the sender starts over, starts the decoder over too.
//
// It solves for the blocks by Gaussian elimination over GF(2), one frame at
// a time, keeping the rows fully reduced: rows[p], when present, is the only
// row with block p in it. A frame that reduces to nothing told it nothing
// new. When every block has its row, each row is that block alone.
type Decoder struct {
	maxPayload int
	stream     uint32
	started    bool
	length     uint32
	block      int
	crc        uint32
	rows       []*row
	rank       int
	seen       map[uint32]bool
	payload    []byte
}

// NewDecoder returns a decoder that refuses payloads, once inflated, larger
// than maxPayload bytes.
func NewDecoder(maxPayload int) *Decoder { return &Decoder{maxPayload: maxPayload} }

func (d *Decoder) reset(f *frame) {
	*d = Decoder{
		maxPayload: d.maxPayload, stream: f.stream, started: true,
		length: f.length, block: int(f.block), crc: f.crc,
		rows: make([]*row, f.blocks()), seen: map[uint32]bool{},
	}
}

// Progress says how far decoding has got.
func (d *Decoder) Progress() Progress {
	return Progress{Known: d.rank, Blocks: len(d.rows), Done: d.payload != nil}
}

// Payload is the rebuilt payload, once Progress says Done.
func (d *Decoder) Payload() []byte { return d.payload }

// ErrCorrupt is returned when every block is in but the message does not
// check out. The decoder has started over; scanning can simply go on.
var ErrCorrupt = errors.New("the QR codes did not add up; scanning again")

// ErrTooLarge is returned when the payload inflates past the decoder's limit.
var ErrTooLarge = errors.New("the QR codes carry more than a request can hold")

// Add takes one scanned QR code. Codes that are not ours, are damaged, or
// were seen already are ignored, with an error saying why.
func (d *Decoder) Add(text string) (Progress, error) {
	if d.payload != nil {
		return d.Progress(), nil
	}
	f, err := parseFrame(text)
	if err != nil {
		return d.Progress(), err
	}
	switch {
	case !d.started || f.stream != d.stream:
		d.reset(f)
	case f.length != d.length || int(f.block) != d.block || f.crc != d.crc:
		return d.Progress(), ErrBadFrame
	}
	if d.seen[f.seq] {
		return d.Progress(), nil
	}
	d.seen[f.seq] = true

	k := len(d.rows)
	v := &row{bits: make([]uint64, (k+63)/64), data: f.data}
	for _, b := range mix(f.stream, f.seq, k) {
		v.bits[b/64] |= 1 << (b % 64)
	}
	// Take out every block already solved for. Each row holds no block
	// another row is solved for, so the order does not matter.
	for p, r := range d.rows {
		if r != nil && v.has(p) {
			v.xor(r)
		}
	}
	pivot := -1
	for i, w := range v.bits {
		if w != 0 {
			pivot = i*64 + bits.TrailingZeros64(w)
			break
		}
	}
	if pivot < 0 {
		return d.Progress(), nil
	}
	for _, r := range d.rows {
		if r != nil && r.has(pivot) {
			r.xor(v)
		}
	}
	d.rows[pivot] = v
	d.rank++
	if d.rank == k {
		return d.finish()
	}
	return d.Progress(), nil
}

func (d *Decoder) finish() (Progress, error) {
	message := make([]byte, 0, len(d.rows)*d.block)
	for _, r := range d.rows {
		message = append(message, r.data...)
	}
	message = message[:d.length]
	if crc32.ChecksumIEEE(message) != d.crc {
		return d.restart(ErrCorrupt)
	}
	// flate reads a bytes.Reader one byte at a time, so what is left in it
	// once the stream has ended is what followed the stream.
	in := bytes.NewReader(message)
	r := flate.NewReader(in)
	payload, err := io.ReadAll(io.LimitReader(r, int64(d.maxPayload)+1))
	if err != nil {
		return d.restart(ErrCorrupt)
	}
	if len(payload) > d.maxPayload {
		return d.restart(ErrTooLarge)
	}
	// The message is the DEFLATE stream and nothing else: bytes after its
	// end are an error, as they are to the wallet's decoder.
	if in.Len() != 0 {
		return d.restart(ErrCorrupt)
	}
	d.payload = payload
	return d.Progress(), nil
}

// restart forgets the stream, so the next frame starts it afresh.
func (d *Decoder) restart(err error) (Progress, error) {
	*d = Decoder{maxPayload: d.maxPayload}
	return d.Progress(), err
}

func xor(dst, src []byte) {
	for i := range dst {
		dst[i] ^= src[i]
	}
}
