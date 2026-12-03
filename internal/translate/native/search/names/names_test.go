package names

import "testing"

func TestResponsibility(t *testing.T) {
	cases := []struct {
		text  string
		last  []string
		first []string
		kind  []string
	}{
		{"费孝通著", []string{"费孝通"}, []string{""}, []string{"author"}},
		{"（哥伦）加西亚·马尔克斯著 ；范晔译", []string{"加西亚·马尔克斯", "范晔"}, []string{"", ""}, []string{"author", "translator"}},
		{"钱理群，温儒敏，吴福辉著", []string{"钱理群", "温儒敏", "吴福辉"}, []string{"", "", ""}, []string{"author", "author", "author"}},
		{"陈众议主编 ; 陈众议[等]著", []string{"陈众议", "陈众议"}, []string{"", ""}, []string{"editor", "author"}},
		{"无名氏续", []string{"无名氏"}, []string{""}, []string{"author"}},
		{"曹雪芹著 ; 高鹗，程伟元整理", []string{"曹雪芹", "高鹗", "程伟元"}, []string{"", "", ""}, []string{"author", "contributor", "contributor"}},
		{"朱光潜著 ; 张隆溪译", []string{"朱光潜", "张隆溪"}, []string{"", ""}, []string{"author", "translator"}},
		{"Fyodor Dostoyevsky", []string{"Dostoyevsky"}, []string{"Fyodor"}, []string{"author"}},
		{"García Márquez, Gabriel", []string{"García Márquez"}, []string{"Gabriel"}, []string{"author"}},
	}
	for _, c := range cases {
		got := Responsibility(c.text)
		if len(got) != len(c.last) {
			t.Fatalf("%q: got %d creators %v", c.text, len(got), got)
		}
		for i := range got {
			person, _ := got[i].(map[string]any)
			if person["lastName"] != c.last[i] || person["firstName"] != c.first[i] || person["creatorType"] != c.kind[i] {
				t.Errorf("%q[%d] = %v, want %s/%s/%s", c.text, i, got[i], c.last[i], c.first[i], c.kind[i])
			}
		}
	}
}

func TestSplit(t *testing.T) {
	cases := []struct{ raw, last, first string }{
		{"García Márquez, Gabriel", "García Márquez", "Gabriel"},
		{"Bolaño, Roberto", "Bolaño", "Roberto"},
		{"Gabriel García Márquez", "Márquez", "Gabriel García"},
		{"Michel de Certeau", "de Certeau", "Michel"},
		{"María Zambrano", "Zambrano", "María"},
		{"Fyodor Dostoyevsky", "Dostoyevsky", "Fyodor"},
		{"Dostoyevsky", "Dostoyevsky", ""},
		{"曹雪芹", "曹雪芹", ""},
	}
	for _, c := range cases {
		last, first := Split(c.raw)
		if last != c.last || first != c.first {
			t.Errorf("Split(%q) = %q, %q want %q, %q", c.raw, last, first, c.last, c.first)
		}
	}
}

func TestPersonCJK(t *testing.T) {
	for _, raw := range []string{"费孝通", "加西亚·马尔克斯", "曹雪芹", "鲁迅"} {
		person := Person(raw)
		if person["lastName"] != raw || person["firstName"] != "" || person["creatorType"] != "author" {
			t.Errorf("Person(%q) = %v", raw, person)
		}
	}
}

func TestPersonCJKInverted(t *testing.T) {
	person := Person("曹, 雪芹")
	if person["lastName"] != "曹" || person["firstName"] != "雪芹" {
		t.Errorf("Person = %v", person)
	}
}

func TestKind(t *testing.T) {
	cases := map[string]string{
		"著": "author", "译": "translator", "主编": "editor", "整理": "contributor", "校注": "contributor", "": "author",
	}
	for raw, want := range cases {
		if got := Kind(raw); got != want {
			t.Errorf("Kind(%q) = %q want %q", raw, got, want)
		}
	}
}
