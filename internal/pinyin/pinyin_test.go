package pinyin

import (
	"testing"
)

func TestPinyinCommon(t *testing.T) {
	cases := []struct {
		r    rune
		want string
	}{
		{'中', "zhong"},
		{'文', "wen"},
		{'标', "biao"},
		{'签', "qian"},
		{'张', "zhang"},
		{'三', "san"},
		{'〇', "ling"},
		{'A', ""},
		{'1', ""},
	}
	for _, tc := range cases {
		if got := Syllable(tc.r); got != tc.want {
			t.Errorf("Syllable(%q) = %q, want %q", tc.r, got, tc.want)
		}
	}
	if got := FirstLetter('中'); got != 'z' {
		t.Fatalf("FirstLetter('中') = %q, want 'z'", got)
	}
	if got := String("深度学习"); got != "shenduxuexi" {
		t.Fatalf("String(深度学习) = %q, want shenduxuexi", got)
	}
}
