package httpapi

import (
	"strings"
	"testing"
)

func TestWallQuery(t *testing.T) {
	f, o := wallQuery("1")
	if !strings.Contains(f, "score > 0") || !strings.Contains(o, "score DESC") {
		t.Errorf("有评分：%q %q", f, o)
	}
	f, o = wallQuery("0")
	if !strings.Contains(f, "score = 0") || strings.Contains(o, "score DESC") {
		t.Errorf("无评分：%q %q", f, o)
	}
	if f, _ = wallQuery(""); f != "" {
		t.Errorf("老版本不该筛选：%q", f)
	}
}
