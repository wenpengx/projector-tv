package tvbox

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

const plain = `//以下内容为互联网收集，只为自用。
{
  "spider": "./fty.jar;md5;abc",
  "sites": [
    {"key":"suoni","name":"🐉┃索尼┃高清","type":1,"api":"https://suoniapi.com/api.php/provide/vod/?ac=list"},
    {"key":"x","name":"爬虫","type":3,"api":"csp_Xxx"},
    {"key":"xml","name":"索尼xml","type":"0","api":"https://suoniapi.com/api.php/provide/vod/at/xml/"}, // 注释
  ],
  "lives": [
    {"name":"肥猫","type":0,"url":"http://我不是.肥猫.live/TV/tvzb.txt"},
    {"name":"本地","type":0,"url":"./libs/tv/tvlive.txt"},
    {"group":"redirect","channels":[{"name":"live","urls":["proxy://do=live&type=txt&ext=aHR0cDovL2EuY29tL2xpdmUudHh0"]}]}
  ]
}`

func TestParsePlain(t *testing.T) {
	cfg, err := Parse([]byte(plain), "https://raw.liucn.cc/box/m.json")
	if err != nil {
		t.Fatal(err)
	}
	cms := cfg.CMSSites()
	if len(cms) != 2 || cms[1].Type != 0 {
		t.Fatalf("cms sites: %+v", cms)
	}
	if len(cfg.Lives) != 3 || cfg.Lives[1].URL != "https://raw.liucn.cc/box/libs/tv/tvlive.txt" || cfg.Lives[2].URL != "http://a.com/live.txt" {
		t.Fatalf("lives: %+v", cfg.Lives)
	}
	if cfg.Count()[3] != 1 {
		t.Fatal("count")
	}
}

func TestParseImageBase64(t *testing.T) {
	body := append([]byte("\xff\xd8\xff\xe0JFIF....binary...."), []byte("abcdEFGH**"+base64.StdEncoding.EncodeToString([]byte(plain)))...)
	cfg, err := Parse(body, "http://www.xn--sss604efuw.cc/tv")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.CMSSites()) != 2 {
		t.Fatal("cms sites from image config")
	}
}

func TestParseCBC(t *testing.T) {
	// 按 FongMi 的格式构造："$#key#$" 包住密钥，"2324" 后是密文 hex，末 13 位是 iv（hex 后 26 位）
	key, iv := "mykey", "1234567890123"
	block, _ := aes.NewCipher([]byte(padEnd(key)))
	pt := []byte(plain)
	p := aes.BlockSize - len(pt)%aes.BlockSize
	pt = append(pt, []byte(strings.Repeat(string(rune(p)), p))...)
	ct := make([]byte, len(pt))
	cipher.NewCBCEncrypter(block, []byte(padEnd(iv))).CryptBlocks(ct, pt)
	data := hex.EncodeToString([]byte("$#"+key+"#$")) + hex.EncodeToString(ct) + hex.EncodeToString([]byte(iv))
	if !strings.HasPrefix(data, "2423") {
		t.Fatalf("构造错误: %s", data[:8])
	}
	cfg, err := Parse([]byte(data), "http://a.com/c.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.CMSSites()) != 2 {
		t.Fatal("cms sites from cbc config")
	}
}

func TestParseMulti(t *testing.T) {
	cfg, err := Parse([]byte(`{"urls":[{"name":"一","url":"./a.json"},{"name":"二","url":"https://b.com/b.json"}]}`), "https://x.com/dir/index.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Refs) != 2 || cfg.Refs[0].URL != "https://x.com/dir/a.json" {
		t.Fatalf("refs: %+v", cfg.Refs)
	}
}

func TestNotConfig(t *testing.T) {
	if _, err := Parse([]byte("<!DOCTYPE html><html></html>"), ""); err == nil {
		t.Fatal("HTML 不应被当成配置")
	}
}
