package httpapi

import (
	"net/http/httptest"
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

func TestAllowAdult(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/cats", nil)
	if allowAdult(r) {
		t.Error("default should disallow adult")
	}
	r2 := httptest.NewRequest("GET", "/api/cats?adult=1", nil)
	if !allowAdult(r2) {
		t.Error("query adult=1 should allow adult")
	}
	r3 := httptest.NewRequest("GET", "/api/cats", nil)
	r3.Header.Set("X-Adult", "1")
	if !allowAdult(r3) {
		t.Error("header X-Adult: 1 should allow adult")
	}
}
