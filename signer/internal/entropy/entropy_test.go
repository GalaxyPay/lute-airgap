package entropy

import (
	"bytes"
	"testing"
)

// fixed stands in for the kernel generator and always gives the same bytes.
type fixed struct{}

func (fixed) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 7
	}
	return len(p), nil
}

func timed(times ...int64) *KeyTimings {
	t := NewKeyTimings()
	for _, at := range times {
		t.Add(at)
	}
	return t
}

func seed(t *testing.T, timings *KeyTimings, kernel bool) []byte {
	t.Helper()
	var s []byte
	var err error
	if kernel {
		s, err = NewSeed(timings, nil)
	} else {
		s, err = NewSeed(timings, fixed{})
	}
	if err != nil || len(s) != 32 {
		t.Fatalf("seed: %d bytes, %v", len(s), err)
	}
	return s
}

func TestSeedDependsOnKeyTimings(t *testing.T) {
	a := seed(t, timed(1000, 2000), false)
	if bytes.Equal(a, seed(t, timed(1000, 2001), false)) {
		t.Fatal("a one-nanosecond difference changed nothing")
	}
	if !bytes.Equal(a, seed(t, timed(1000, 2000), false)) {
		t.Fatal("same inputs gave different seeds")
	}
}

func TestSeedDependsOnTheKernelWithNoKeyPresses(t *testing.T) {
	if bytes.Equal(seed(t, timed(), true), seed(t, timed(), true)) {
		t.Fatal("two seeds from the kernel generator were equal")
	}
}

func TestPoolKeepsCollectingAfterASeed(t *testing.T) {
	pool := timed(1000)
	first := seed(t, pool, false)
	if !bytes.Equal(first, seed(t, pool, false)) {
		t.Fatal("taking a seed disturbed the pool")
	}
	pool.Add(5000)
	if pool.Count() != 2 || bytes.Equal(first, seed(t, pool, false)) {
		t.Fatal("a later key press did not change the next seed")
	}
}
