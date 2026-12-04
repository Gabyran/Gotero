package nreader

import (
	"testing"
)

func TestPoolTrimDropsReferences(t *testing.T) {
	p := NewPool(4, 32<<20)
	img1 := p.Get(1000, 1000)
	img2 := p.Get(1000, 1000)
	p.Put(img1)
	p.Put(img2)

	if st := p.Stats(); st.Idle != 2 || st.Live != 0 || st.Bytes == 0 {
		t.Fatalf("unexpected stats before Trim: %+v", st)
	}

	p.Trim()
	if st := p.Stats(); st.Idle != 0 || st.Live != 0 || st.Bytes != 0 {
		t.Fatalf("unexpected stats after Trim: %+v", st)
	}
	if len(p.free) != 0 {
		t.Fatalf("expected p.free to be empty after Trim, got %d keys", len(p.free))
	}

	// Verify Get also clears empty buckets and zeroes popped slots.
	img3 := p.Get(800, 600)
	p.Put(img3)
	reused := p.Get(800, 600)
	if reused != img3 {
		t.Fatalf("expected reused buffer")
	}
	if len(p.free) != 0 {
		t.Fatalf("expected p.free to delete empty bucket after Get, got %d keys", len(p.free))
	}
	p.Put(reused)
	p.Trim()
}
