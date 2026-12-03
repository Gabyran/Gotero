package sync

import (
	"encoding/json"
	"errors"
	gosync "sync"
	"testing"
	"time"
)

func TestHLCCompareAndStringOrder(t *testing.T) {
	a := HLC{Wall: 1700000000000, Logical: 0, DeviceID: "devA"}
	b := HLC{Wall: 1700000000000, Logical: 0, DeviceID: "devB"}
	c := HLC{Wall: 1700000000000, Logical: 1, DeviceID: "devA"}
	d := HLC{Wall: 1700000000001, Logical: 0, DeviceID: "devA"}

	ordered := []HLC{a, b, c, d}
	for i := 0; i < len(ordered); i++ {
		if ordered[i].Compare(ordered[i]) != 0 || !ordered[i].Equal(ordered[i]) {
			t.Fatalf("reflexivity failed at %d", i)
		}
		for j := i + 1; j < len(ordered); j++ {
			if ordered[i].Compare(ordered[j]) >= 0 || !ordered[i].Before(ordered[j]) {
				t.Fatalf("expected %v < %v", ordered[i], ordered[j])
			}
			if ordered[j].Compare(ordered[i]) <= 0 || !ordered[j].After(ordered[i]) {
				t.Fatalf("expected %v > %v", ordered[j], ordered[i])
			}
			if ordered[i].String() >= ordered[j].String() {
				t.Fatalf("expected lexicographic %q < %q", ordered[i].String(), ordered[j].String())
			}
		}
	}
}

func TestHLCStringAndJSONRoundTrip(t *testing.T) {
	orig := HLC{Wall: 1796200000123, Logical: 42, DeviceID: "mac-mini-01"}
	s := orig.String()
	parsed, err := ParseHLC(s)
	if err != nil {
		t.Fatalf("ParseHLC(%q): %v", s, err)
	}
	if !parsed.Equal(orig) {
		t.Fatalf("parsed=%+v want=%+v", parsed, orig)
	}

	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	var fromObj HLC
	if err := json.Unmarshal(raw, &fromObj); err != nil {
		t.Fatalf("UnmarshalJSON object: %v", err)
	}
	if !fromObj.Equal(orig) {
		t.Fatalf("fromObj=%+v want=%+v", fromObj, orig)
	}

	var fromStr HLC
	if err := json.Unmarshal([]byte(`"`+s+`"`), &fromStr); err != nil {
		t.Fatalf("UnmarshalJSON string: %v", err)
	}
	if !fromStr.Equal(orig) {
		t.Fatalf("fromStr=%+v want=%+v", fromStr, orig)
	}
}

func TestClockMonotonicAndBackwardDrift(t *testing.T) {
	nowMS := int64(1700000000000)
	clk := NewClock("dev1", WithNow(func() time.Time {
		return time.UnixMilli(nowMS)
	}))

	t1 := clk.Now()
	t2 := clk.Now()
	if !t2.After(t1) || t2.Logical != 1 || t2.Wall != nowMS {
		t.Fatalf("t1=%+v t2=%+v", t1, t2)
	}

	// Simulate physical clock jumping backwards by 10 seconds.
	nowMS -= 10_000
	t3 := clk.Now()
	if !t3.After(t2) || t3.Wall != t2.Wall || t3.Logical != 2 {
		t.Fatalf("backward clock jump broke monotonicity: t2=%+v t3=%+v", t2, t3)
	}

	// Physical clock catches up beyond watermark.
	nowMS += 20_000
	t4 := clk.Now()
	if !t4.After(t3) || t4.Wall != nowMS || t4.Logical != 0 {
		t.Fatalf("forward advance: t3=%+v t4=%+v", t3, t4)
	}
}

func TestClockObserveAndDriftProtection(t *testing.T) {
	nowMS := int64(1700000000000)
	clk := NewClock("devA",
		WithNow(func() time.Time { return time.UnixMilli(nowMS) }),
		WithMaxDrift(5*time.Minute),
	)
	local := clk.Now()

	// Slight forward drift (30s ahead on remote) is absorbed cleanly.
	remoteAhead := HLC{Wall: nowMS + 30_000, Logical: 7, DeviceID: "devB"}
	obs, err := clk.Observe(remoteAhead)
	if err != nil {
		t.Fatalf("Observe slight drift: %v", err)
	}
	if !obs.After(local) || !obs.After(remoteAhead) {
		t.Fatalf("obs=%+v not after local=%+v and remote=%+v", obs, local, remoteAhead)
	}
	if obs.Wall != remoteAhead.Wall || obs.Logical != 8 || obs.DeviceID != "devA" {
		t.Fatalf("unexpected obs=%+v", obs)
	}

	// Equal wall case picks max logical + 1.
	remoteEqual := HLC{Wall: obs.Wall, Logical: 20, DeviceID: "devC"}
	obs2, err := clk.Observe(remoteEqual)
	if err != nil {
		t.Fatalf("Observe equal wall: %v", err)
	}
	if obs2.Wall != obs.Wall || obs2.Logical != 21 {
		t.Fatalf("obs2=%+v", obs2)
	}

	// Extreme drift (> 5 minutes) is rejected.
	remoteFar := HLC{Wall: nowMS + int64((10 * time.Minute).Milliseconds()), Logical: 0, DeviceID: "devBad"}
	if _, err := clk.Observe(remoteFar); !errors.Is(err, ErrClockDrift) {
		t.Fatalf("expected ErrClockDrift, got %v", err)
	}
}

func TestClockConcurrentMonotonicity(t *testing.T) {
	clk := NewClock("dev-concurrent")
	const workers = 8
	const perWorker = 100
	results := make(chan HLC, workers*perWorker)
	var wg gosync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var prev HLC
			for i := 0; i < perWorker; i++ {
				cur := clk.Now()
				if !prev.IsZero() && !cur.After(prev) {
					t.Errorf("non-monotonic within goroutine: %v <= %v", cur, prev)
				}
				prev = cur
				results <- cur
			}
		}()
	}
	wg.Wait()
	close(results)

	seen := map[string]bool{}
	for h := range results {
		k := h.String()
		if seen[k] {
			t.Fatalf("duplicate HLC %s", k)
		}
		seen[k] = true
	}
}
