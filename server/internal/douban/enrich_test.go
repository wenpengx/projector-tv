package douban

import (
	"encoding/json"
	"testing"

	"projectortv/internal/norm"
)

const sample = `[
 {"layout":"subject","target_type":"tv","target":{"id":"3314870","title":"潜伏","year":"2008","rating":{"value":9.5}}},
 {"layout":"subject","target_type":"tv","target":{"id":"4817901","title":"潜伏","year":"2010","rating":{"value":7.9}}},
 {"layout":"subject","target_type":"movie","target":{"id":"111","title":"潜伏","year":"2008","rating":{"value":6.1}}},
 {"layout":"subject","target_type":"tv","target":{"id":"37525017","title":"潜伏6","year":"2026","rating":{"value":6.6}}}
]`

func TestMatch(t *testing.T) {
	var items []hit
	if err := json.Unmarshal([]byte(sample), &items); err != nil {
		t.Fatal(err)
	}
	n := norm.Title("潜伏")
	if id, s := match(n, norm.CatTV, 2008, items); id != 3314870 || s != 9.5 {
		t.Errorf("电视剧 2008 => %d %v", id, s)
	}
	if id, _ := match(n, norm.CatTV, 2009, items); id != 3314870 && id != 4817901 {
		t.Errorf("年份差 1 应该能匹配：%d", id)
	}
	if id, s := match(n, norm.CatMovie, 2008, items); id != 111 || s != 6.1 {
		t.Errorf("电影 => %d %v", id, s)
	}
	if id, _ := match(n, norm.CatTV, 0, items); id != 0 {
		t.Errorf("不知道年份且有多个同名，不应匹配：%d", id)
	}
	if id, _ := match(n, norm.CatTV, 2020, items); id != 0 {
		t.Errorf("年份对不上不应匹配：%d", id)
	}
}

func TestMatchSimple(t *testing.T) {
	n := norm.Title("流浪地球")
	if !matchSimple(n, 2019, "流浪地球", "2019-02-05", 9.2) {
		t.Error("exact match should succeed")
	}
	if matchSimple(n, 2019, "流浪地球2", "2023-01-22", 9.3) {
		t.Error("different title should not match")
	}
	if matchSimple(n, 2019, "流浪地球", "2025-01-01", 8.0) {
		t.Error("year diff > 1 should not match")
	}
}
