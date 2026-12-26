// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package link

import (
	"testing"
	"time"

	"github.com/AFK-in-RL/tsubasa/internal/cc"
)

func TestGenerationRepairBudget(t *testing.T) {
	l := &Link{maxGen: 16}
	l.SetRedundancy(13)
	for _, tc := range []struct{ k, more, want int }{
		{1, 0, 3}, {1, 1, 3}, {4, 0, 5}, {5, 0, 6},
		{8, 0, 9}, {16, 0, 13}, {32, 0, 13},
	} {
		if got := l.genRepairsLocked(tc.k, tc.more); got != tc.want {
			t.Errorf("k=%d more=%d: got %d, want %d", tc.k, tc.more, got, tc.want)
		}
	}
	if got := l.Redundancy(); got != 13 {
		t.Errorf("stored peer quota = %d, want 13", got)
	}
	l.SetRedundancy(2)
	if got := l.genRepairsLocked(4, 0); got != 2 {
		t.Errorf("already sparse quota: got %d, want 2", got)
	}
	l.SetRedundancy(0)
	if got := l.genRepairsLocked(1, 0); got != 0 {
		t.Errorf("explicit zero quota: got %d", got)
	}
	fresh := &Link{maxGen: 16}
	if got := fresh.genRepairsLocked(1, 1); got != firstRepairs+1 {
		t.Errorf("before feedback: got %d, want %d", got, firstRepairs+1)
	}
}

func TestAloneChargesRepairs(t *testing.T) {
	l := &Link{maxGen: 16}
	l.SetRedundancy(13)
	now := time.Unix(100, 0)
	// 60 kB/s would admit every packet under source-only accounting.
	const packets = 100
	admitted := 0
	for i := 0; i < packets; i++ {
		if l.aloneLocked(1200, now.Add(time.Duration(i)*20*time.Millisecond)) {
			admitted++
		}
	}
	// Initial burst plus two seconds of credit, at four packets per admission.
	if admitted == 0 || admitted > aloneRate*2100/1000/(4*1200) {
		t.Fatalf("admitted %d of %d isolated generations", admitted, packets)
	}
}

func TestInheritPathRatesByID(t *testing.T) {
	old := []cc.Resume{
		{Bandwidth: 100000, MinRTT: 50 * time.Millisecond},
		{Bandwidth: 900000, MinRTT: 70 * time.Millisecond, More: true},
		{Bandwidth: 250000, MinRTT: 60 * time.Millisecond, Seen: 0.2},
		{Bandwidth: 400000, MinRTT: 80 * time.Millisecond, Loss: 0.1},
	}
	for _, tc := range []struct{ newN, missing int }{
		{4, -1}, {4, 1}, {2, -1}, {6, -1},
	} {
		got := make([]cc.Resume, tc.newN)
		calls := make([]int, tc.newN)
		inheritPathRates(len(old), tc.newN, func(id int) (cc.Resume, bool) {
			return old[id], id != tc.missing
		}, func(id int, r cc.Resume) {
			got[id] = r
			calls[id]++
		})
		for id := range got {
			if id >= len(old) || id == tc.missing {
				if calls[id] != 0 {
					t.Errorf("newN=%d: unexpected resume on path %d", tc.newN, id)
				}
				continue
			}
			if calls[id] != 1 || got[id] != old[id] {
				t.Errorf("path %d: %d calls, hint %+v; want one call with %+v",
					id, calls[id], got[id], old[id])
			}
		}
	}
}
