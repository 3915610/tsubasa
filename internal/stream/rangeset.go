// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stream

// rangeSet is a set of uint64 values kept as sorted, disjoint, non-adjacent
// half-open ranges [start, end). It holds packet numbers received, stream bytes
// acknowledged, and stream bytes to send again; the sets stay small (a few
// ranges each) in practice, so a slice is enough.
type rangeSet struct {
	r []span
}

type span struct{ start, end uint64 }

func (s *rangeSet) empty() bool { return len(s.r) == 0 }

// add inserts [start, end), merging what it touches.
func (s *rangeSet) add(start, end uint64) {
	if start >= end {
		return
	}
	i := 0
	for i < len(s.r) && s.r[i].end < start {
		i++
	}
	j := i
	for j < len(s.r) && s.r[j].start <= end {
		if s.r[j].start < start {
			start = s.r[j].start
		}
		if s.r[j].end > end {
			end = s.r[j].end
		}
		j++
	}
	s.r = append(s.r[:i], append([]span{{start, end}}, s.r[j:]...)...)
}

// remove deletes [start, end).
func (s *rangeSet) remove(start, end uint64) {
	if start >= end {
		return
	}
	out := s.r[:0:0]
	for _, x := range s.r {
		if x.end <= start || x.start >= end {
			out = append(out, x)
			continue
		}
		if x.start < start {
			out = append(out, span{x.start, start})
		}
		if x.end > end {
			out = append(out, span{end, x.end})
		}
	}
	s.r = out
}

// contains reports whether v is in the set.
func (s *rangeSet) contains(v uint64) bool {
	for _, x := range s.r {
		if v < x.start {
			return false
		}
		if v < x.end {
			return true
		}
	}
	return false
}

// covers reports whether all of [start, end) is in the set.
func (s *rangeSet) covers(start, end uint64) bool {
	if start >= end {
		return true
	}
	for _, x := range s.r {
		if x.start <= start && end <= x.end {
			return true
		}
	}
	return false
}

// prefixEnd is the end of the range that starts at from, or from itself when
// from is not in the set: how far the set runs on unbroken from there.
func (s *rangeSet) prefixEnd(from uint64) uint64 {
	for _, x := range s.r {
		if x.start <= from && from < x.end {
			return x.end
		}
	}
	return from
}

// first returns the lowest range.
func (s *rangeSet) first() (span, bool) {
	if len(s.r) == 0 {
		return span{}, false
	}
	return s.r[0], true
}

// trimBelow drops everything below v.
func (s *rangeSet) trimBelow(v uint64) { s.remove(0, v) }

// keepNewest drops the lowest ranges until at most n remain.
func (s *rangeSet) keepNewest(n int) {
	if len(s.r) > n {
		s.r = append(s.r[:0:0], s.r[len(s.r)-n:]...)
	}
}

// size is how many values the set holds.
func (s *rangeSet) size() uint64 {
	var n uint64
	for _, x := range s.r {
		n += x.end - x.start
	}
	return n
}
