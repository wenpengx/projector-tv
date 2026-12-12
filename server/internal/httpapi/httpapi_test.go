package httpapi

import "testing"

func TestTopCat(t *testing.T) {
	for name, want := range map[string]string{"电影": "movie", "电视剧": "tv", "伦理": "adult", "全部": "", "": "", "乱写": ""} {
		if got := topCat(name); got != want {
			t.Errorf("topCat(%q) = %q, 想要 %q", name, got, want)
		}
	}
}
