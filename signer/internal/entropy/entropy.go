// Package entropy makes the seeds new keys are built from.
//
// The kernel generator supplies 64 bytes and is the source a key rests on.
// Hashed in beside it is the arrival time, in nanoseconds, of every key the
// user has pressed since the signer started: typing the passphrase, moving
// through menus. That costs the user nothing, and means a key does not depend
// on the kernel generator alone.
//
// Only timings are recorded, never which key was pressed, so the pool holds
// nothing about the passphrase.
package entropy

import (
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"hash"
	"io"
)

const domain = "lute-airgap:seed:v2"

// KeyTimings is a running digest of key-press times for the session.
type KeyTimings struct {
	h     hash.Hash
	count int
}

func NewKeyTimings() *KeyTimings {
	h := sha512.New()
	h.Write([]byte(domain + ":keys"))
	return &KeyTimings{h: h}
}

// Add records one key press. nanos is a monotonic clock reading.
func (t *KeyTimings) Add(nanos int64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(nanos))
	t.h.Write(b[:])
	t.count++
}

// Count is the number of key presses recorded.
func (t *KeyTimings) Count() int { return t.count }

// digest covers everything so far; the pool keeps collecting afterwards.
func (t *KeyTimings) digest() []byte { return t.h.Sum(nil) }

// NewSeed returns 32 bytes for a new key: SHA-512(domain, kernel bytes, key
// timings), truncated. It is as unpredictable as the better of the two
// inputs. kernel is crypto/rand.Reader except in tests.
func NewSeed(t *KeyTimings, kernel io.Reader) ([]byte, error) {
	if kernel == nil {
		kernel = rand.Reader
	}
	os := make([]byte, 64)
	if _, err := io.ReadFull(kernel, os); err != nil {
		return nil, err
	}
	keys := t.digest()
	h := sha512.New()
	h.Write([]byte(domain + ":final"))
	h.Write(os)
	h.Write(keys)
	out := h.Sum(nil)
	seed := append([]byte(nil), out[:32]...)
	for _, b := range [][]byte{out, os, keys} {
		for i := range b {
			b[i] = 0
		}
	}
	return seed, nil
}
