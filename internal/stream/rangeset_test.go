// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stream

import (
	"math/rand"
	"testing"
)

// The set against a plain map of members, under random adds and removes.
func TestRangeSetAgainstAMap(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for round := 0; round < 200; round++ {
		var s rangeSet
		m := map[uint64]bool{}
		for op := 0; op < 60; op++ {
			a := uint64(rng.Intn(100))
			b := a + uint64(rng.Intn(15))
			if rng.Intn(3) == 0 {
				s.remove(a, b)
				for v := a; v < b; v++ {
					delete(m, v)
				}
			} else {
				s.add(a, b)
				for v := a; v < b; v++ {
					m[v] = true
				}
			}
			for v := uint64(0); v < 120; v++ {
				if s.contains(v) != m[v] {
					t.Fatalf("round %d op %d: contains(%d) = %v, want %v; set %v", round, op, v, s.contains(v), m[v], s.r)
				}
			}
			if s.size() != uint64(len(m)) {
				t.Fatalf("size %d, want %d", s.size(), len(m))
			}
			for i := 1; i < len(s.r); i++ {
				if s.r[i-1].end >= s.r[i].start {
					t.Fatalf("ranges touch or overlap: %v", s.r)
				}
			}
		}
	}
}

func TestRangeSetCoversAndPrefix(t *testing.T) {
	var s rangeSet
	s.add(10, 20)
	s.add(30, 40)
	if !s.covers(12, 18) || s.covers(15, 25) || !s.covers(5, 5) {
		t.Fatal("covers wrong")
	}
	if s.prefixEnd(10) != 20 || s.prefixEnd(25) != 25 || s.prefixEnd(35) != 40 {
		t.Fatal("prefixEnd wrong")
	}
	s.add(20, 30)
	if s.prefixEnd(10) != 40 || len(s.r) != 1 {
		t.Fatalf("adjacent ranges not merged: %v", s.r)
	}
	s.keepNewest(1)
	s.add(50, 60)
	s.keepNewest(1)
	if f, _ := s.first(); f.start != 50 {
		t.Fatalf("keepNewest kept %v", s.r)
	}
}
