package tokenize

import (
	"testing"
)

func TestGrams(t *testing.T) {
	uni, bi := Grams("摘 要：乌纳穆诺 Límites\n元小说")
	if uni != "摘 要 乌 纳 穆 诺 元 小 说" {
		t.Errorf("uni %q", uni)
	}
	if bi != "摘要 乌纳 纳穆 穆诺 limites 元小 小说" {
		t.Errorf("bi %q", bi)
	}
	for in, want := range map[string]string{
		"乌纳穆诺":  `bi:"乌纳 纳穆 穆诺"`,
		"雾":     `uni:"雾"`,
		"gamon": `bi:"gamon"*`,
		"九八年":   `bi:"九八 八年"`,
	} {
		if got := GramQuery(in); got != want {
			t.Errorf("%q: got %s want %s", in, got, want)
		}
	}
}
