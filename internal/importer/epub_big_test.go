package importer

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func bigEPUB(tb testing.TB, chapters, runesPerChapter int) []byte {
	tb.Helper()
	alphabet := []rune("山川风月云雨雪花灯火书页文字江湖夜航船雾港手记陆怀川记忆现实交错")
	var chaptersText []string
	n := 0
	for i := 0; i < chapters; i++ {
		var sb strings.Builder
		for j := 0; j < runesPerChapter; j++ {
			sb.WriteRune(alphabet[n%len(alphabet)])
			n++
			if j%40 == 39 {
				sb.WriteByte('\n')
			}
		}
		chaptersText = append(chaptersText, fmt.Sprintf("第%d章 %d\n%s", i+1, i, sb.String()))
	}
	return makeEPUB(tb, 3, chaptersText)
}

func TestExtractEPUBBig(t *testing.T) {
	data := bigEPUB(t, 300, 1667)
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak atomic.Uint64
	peak.Store(base.HeapAlloc)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peak.Load() {
				peak.Store(m.HeapAlloc)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	text, chapters, err := ExtractEPUBText(context.Background(), data)
	close(stop)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if chapters != 300 {
		t.Fatalf("chapters = %d", chapters)
	}
	if n := len([]rune(text)); n < 480_000 || n > maxExtractRunes+10_000 {
		t.Fatalf("runes = %d", n)
	}
	growth := peak.Load() - base.HeapAlloc
	limit := uint64(48 << 20)
	if growth > limit {
		t.Fatalf("抽取 50 万字峰值涨了 %d MB，超过上限 %d MB", growth>>20, limit>>20)
	}
	t.Logf("50 万字 300 章：%d 字，%d 章，峰值堆增长 %.1f MB", len([]rune(text)), chapters, float64(growth)/(1<<20))
}

func BenchmarkExtractEPUBBig(b *testing.B) {
	data := bigEPUB(b, 300, 1667)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		text, chapters, err := ExtractEPUBText(context.Background(), data)
		if err != nil {
			b.Fatal(err)
		}
		if chapters != 300 || len(text) == 0 {
			b.Fatalf("chapters=%d len=%d", chapters, len(text))
		}
	}
}
