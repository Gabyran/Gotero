package jpx

import (
	"context"
	"os"
	"testing"
)

func BenchmarkDecode_RGB97(b *testing.B) {
	data := load(b, "rgb_97.jp2")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		img, err := Decode(context.Background(), data, 0)
		if err != nil {
			b.Fatal(err)
		}
		_ = img.Bytes8()
	}
}

func BenchmarkDecode_EnvFile(b *testing.B) {
	path := os.Getenv("JPX_BENCH_FILE")
	if path == "" {
		b.Skip("set JPX_BENCH_FILE to benchmark a large JP2/J2K file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	for _, reduce := range []int{0, 1, 2, 4} {
		b.Run("reduce="+string(rune('0'+reduce)), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				img, err := Decode(context.Background(), data, reduce)
				if err != nil {
					b.Fatal(err)
				}
				_ = img.Bytes8()
			}
		})
	}
}
