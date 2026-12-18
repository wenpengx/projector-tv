// Package norm 负责"放在一起"的规则：片名归一、大类映射、拼音、站点名清洗。
package norm

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// 大类代码。顺序就是 App 顶部栏/「更多」里的顺序。
const (
	CatMovie   = "movie"
	CatTV      = "tv"
	CatVariety = "variety"
	CatAnime   = "anime"
	CatDoc     = "doc"
	CatShort   = "short"
	CatSports  = "sports"
	CatAdult   = "adult"
	CatOther   = "other"
)

// Cats 是全部大类及中文名。
var Cats = []struct{ Code, Name string }{
	{CatMovie, "电影"}, {CatTV, "电视剧"}, {CatVariety, "综艺"}, {CatAnime, "动漫"},
	{CatDoc, "纪录片"}, {CatShort, "短剧"}, {CatSports, "体育"}, {CatAdult, "18+"}, {CatOther, "其他"},
}

// CatName 返回大类中文名。
func CatName(code string) string {
	for _, c := range Cats {
		if c.Code == code {
			return c.Name
		}
	}
	return "其他"
}

// Halfwidth 全角转半角。
func Halfwidth(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 0x3000:
			r = ' '
		case r >= 0xFF01 && r <= 0xFF5E:
			r -= 0xFEE0
		}
		b.WriteRune(r)
	}
	return b.String()
}

var cnDigits = map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

// cnNum 把"十二""二十三""三"这类中文数字转成阿拉伯数字（1~99）。
func cnNum(s string) (int, bool) {
	rs := []rune(s)
	if len(rs) == 0 {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	n := 0
	if i := strings.IndexRune(s, '十'); i >= 0 {
		left := []rune(s[:i])
		right := []rune(s[i+len("十"):])
		tens := 1
		if len(left) == 1 {
			v, ok := cnDigits[left[0]]
			if !ok {
				return 0, false
			}
			tens = v
		} else if len(left) > 1 {
			return 0, false
		}
		n = tens * 10
		if len(right) == 1 {
			v, ok := cnDigits[right[0]]
			if !ok {
				return 0, false
			}
			n += v
		} else if len(right) > 1 {
			return 0, false
		}
		return n, true
	}
	if len(rs) == 1 {
		v, ok := cnDigits[rs[0]]
		return v, ok
	}
	return 0, false
}

var (
	reBracket = regexp.MustCompile(`[\(\[【（〔［][^\)\]】）〕］]*[\)\]】）〕］]`)
	reSeason  = regexp.MustCompile(`第([0-9零〇一二两三四五六七八九十]+)([季部])`)
	reSeasonE = regexp.MustCompile(`(?i)\bs(?:eason)?\s*0*([0-9]{1,2})\b`)
	// 版本/画质/语言后缀，对合并没有意义
	noise = []string{
		"国粤双语", "国英双语", "中英双字", "中英字幕", "中文字幕", "双语字幕", "未删减版", "无删减版", "导演剪辑版",
		"抢先版", "尝鲜版", "完整版", "加长版", "修复版", "重制版", "典藏版", "纪念版", "特别版", "纯净版", "中字版",
		"未删减", "无删减", "高清版", "蓝光版", "原声版", "国语版", "粤语版", "杜比视界", "无水印",
		"普通话", "国语", "粤语", "国粤", "台配", "港版", "韩版", "美版", "日版", "双语", "双字", "中字", "原声",
		"高清", "超清", "蓝光", "抢先", "尝鲜", "枪版", "正片", "全集", "完结", "臻彩", "高码", "60帧",
	}
	reASCIINoise = regexp.MustCompile(`\b(1080p|720p|2160p|4k|hdtc|hd|tc|ts|cam|bd|dvd|hdr|remux|webdl|bluray)\b`)
)

// 常见繁简对照（片名去重用，避免「無間道」和「无间道」分成两部）
var tradToSimp = map[rune]rune{
	'國': '国', '劇': '剧', '傳': '传', '龍': '龙', '愛': '爱', '風': '风', '雲': '云', '戰': '战', '劍': '剑', '俠': '侠',
	'記': '记', '夢': '梦', '無': '无', '與': '与', '為': '为', '開': '开', '關': '关', '門': '门', '間': '间', '時': '时',
	'書': '书', '畫': '画', '話': '话', '語': '语', '說': '说', '請': '请', '誰': '谁', '讓': '让', '變': '变', '動': '动',
	'機': '机', '飛': '飞', '車': '车', '馬': '马', '鳥': '鸟', '魚': '鱼', '華': '华', '東': '东', '長': '长', '廣': '广',
	'紅': '红', '藍': '蓝', '綠': '绿', '黃': '黄', '銀': '银', '鐵': '铁', '鋼': '钢', '電': '电', '視': '视', '聽': '听',
	'見': '见', '親': '亲', '師': '师', '學': '学', '園': '园', '團': '团', '圖': '图', '圓': '圆', '場': '场', '壞': '坏',
	'報': '报', '壓': '压', '奪': '夺', '獎': '奖', '婦': '妇', '媽': '妈', '實': '实', '寫': '写', '寶': '宝', '導': '导',
	'將': '将', '專': '专', '對': '对', '層': '层', '島': '岛', '歲': '岁', '帶': '带', '幫': '帮', '慶': '庆', '應': '应',
	'廳': '厅', '張': '张', '強': '强', '彈': '弹', '當': '当', '錄': '录', '從': '从', '復': '复', '憶': '忆', '懷': '怀',
	'戀': '恋', '態': '态', '總': '总', '惡': '恶', '驚': '惊', '戲': '戏', '戶': '户', '執': '执', '換': '换', '搶': '抢',
	'攝': '摄', '敵': '敌', '數': '数', '斷': '断', '舊': '旧', '曉': '晓', '會': '会', '殺': '杀', '雜': '杂', '權': '权',
	'條': '条', '來': '来', '極': '极', '槍': '枪', '樂': '乐', '樓': '楼', '標': '标', '樣': '样', '樹': '树', '橋': '桥',
	'檔': '档', '檢': '检', '歡': '欢', '歸': '归', '氣': '气', '決': '决', '沒': '没', '溫': '温', '滅': '灭', '漢': '汉',
	'滿': '满', '漁': '渔', '潔': '洁', '潛': '潜', '澤': '泽', '濟': '济', '濤': '涛', '濱': '滨', '灣': '湾', '燈': '灯',
	'靈': '灵', '災': '灾', '點': '点', '熱': '热', '爺': '爷', '爾': '尔', '牆': '墙', '獨': '独', '獵': '猎', '獸': '兽',
	'獻': '献', '現': '现', '環': '环', '產': '产', '異': '异', '發': '发', '盡': '尽', '監': '监', '盤': '盘', '眾': '众',
	'碼': '码', '確': '确', '禮': '礼', '離': '离', '種': '种', '稱': '称', '積': '积', '穩': '稳', '窮': '穷', '競': '竞',
	'筆': '笔', '築': '筑', '簡': '简', '簽': '签', '籃': '篮', '紀': '纪', '約': '约', '納': '纳', '純': '纯', '紙': '纸',
	'級': '级', '紛': '纷', '細': '细', '終': '终', '組': '组', '結': '结', '絕': '绝', '絡': '络', '給': '给', '統': '统',
	'絲': '丝', '經': '经', '綜': '综', '維': '维', '綱': '纲', '網': '网', '緊': '紧', '線': '线', '練': '练', '織': '织',
	'繪': '绘', '繼': '继', '續': '续', '羅': '罗', '罰': '罚', '義': '义', '習': '习', '聯': '联', '聰': '聪', '聲': '声',
	'職': '职', '勝': '胜', '腦': '脑', '腳': '脚', '脫': '脱', '臉': '脸', '臨': '临', '臺': '台', '興': '兴', '舉': '举',
	'艦': '舰', '艱': '艰', '艷': '艳', '藝': '艺', '節': '节', '範': '范', '萬': '万', '葉': '叶', '藥': '药', '蘇': '苏',
	'蘭': '兰', '處': '处', '虛': '虚', '號': '号', '虧': '亏', '蟲': '虫', '衛': '卫', '裝': '装', '補': '补', '襲': '袭',
	'規': '规', '覺': '觉', '覽': '览', '觀': '观', '觸': '触', '計': '计', '討': '讨', '訓': '训', '設': '设', '許': '许',
	'訴': '诉', '診': '诊', '評': '评', '詞': '词', '試': '试', '詩': '诗', '該': '该', '詳': '详', '誤': '误', '課': '课',
	'調': '调', '談': '谈', '論': '论', '諸': '诸', '諾': '诺', '謀': '谋', '謂': '谓', '講': '讲', '謝': '谢', '證': '证',
	'識': '识', '譜': '谱', '譯': '译', '議': '议', '護': '护', '譽': '誉', '讀': '读', '讚': '赞', '貝': '贝', '貞': '贞',
	'負': '负', '財': '财', '貢': '贡', '貧': '贫', '貨': '货', '貪': '贪', '責': '责', '貴': '贵', '買': '买', '費': '费',
	'賀': '贺', '資': '资', '賊': '贼', '賓': '宾', '賞': '赏', '賠': '赔', '賢': '贤', '賣': '卖', '質': '质', '賭': '赌',
	'賴': '赖', '賺': '赚', '賽': '赛', '贈': '赠', '贊': '赞', '贏': '赢', '趙': '赵', '趕': '赶', '躍': '跃', '軍': '军',
	'軒': '轩', '軟': '软', '轉': '转', '輪': '轮', '轟': '轰', '輕': '轻', '載': '载', '較': '较', '輔': '辅', '輛': '辆',
	'輝': '辉', '輩': '辈', '輯': '辑', '輸': '输', '辦': '办', '辭': '辞', '辯': '辩', '農': '农', '運': '运', '過': '过',
	'達': '达', '違': '违', '遙': '遥', '遠': '远', '適': '适', '遲': '迟', '遷': '迁', '選': '选', '遺': '遗', '遼': '辽',
	'邁': '迈', '還': '还', '這': '这', '進': '进', '連': '连', '週': '周', '遊': '游', '鄧': '邓', '鄭': '郑', '鄰': '邻',
	'醫': '医', '釋': '释', '裡': '里', '針': '针', '釣': '钓', '銅': '铜', '銘': '铭', '銳': '锐', '銷': '销', '鋒': '锋',
	'錯': '错', '錢': '钱', '錦': '锦', '錫': '锡', '鍵': '键', '鍾': '钟', '鎮': '镇', '鏡': '镜', '鑑': '鉴', '閃': '闪',
	'閉': '闭', '閒': '闲', '閣': '阁', '閱': '阅', '閻': '阎', '闆': '板', '闊': '阔', '陣': '阵', '陰': '阴', '陳': '陈',
	'陸': '陆', '陽': '阳', '隊': '队', '階': '阶', '際': '际', '隨': '随', '險': '险', '隱': '隐', '隻': '只', '雙': '双',
	'雞': '鸡', '難': '难', '霧': '雾', '韓': '韩', '響': '响', '頁': '页', '頂': '顶', '項': '项', '順': '顺', '須': '须',
	'預': '预', '領': '领', '頗': '颇', '頸': '颈', '頻': '频', '頭': '头', '題': '题', '額': '额', '顏': '颜', '願': '愿',
	'類': '类', '顧': '顾', '顯': '显', '飯': '饭', '飲': '饮', '飾': '饰', '餅': '饼', '養': '养', '館': '馆', '餘': '余',
	'駐': '驻', '駕': '驾', '駛': '驶', '騎': '骑', '騙': '骗', '騷': '骚', '驅': '驱', '驗': '验', '體': '体', '髮': '发',
	'鬥': '斗', '鬧': '闹', '鬱': '郁', '魯': '鲁', '鮮': '鲜', '鯨': '鲸', '鳳': '凤', '鳴': '鸣', '鴉': '鸦', '鴨': '鸭',
	'鴻': '鸿', '鵝': '鹅', '鷹': '鹰', '黨': '党', '齊': '齐', '龜': '龟',
}

func toSimplified(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if sr, ok := tradToSimp[r]; ok {
			b.WriteRune(sr)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Title 把片名归一成合并用的键：全角转半角、繁转简、小写、去括号内容、去版本/语言后缀、
// "第二季"统一成"第2季"、去掉空格和标点。保留季数，避免不同季被合并。
func Title(s string) string {
	s = strings.ToLower(toSimplified(Halfwidth(strings.TrimSpace(s))))
	s = reBracket.ReplaceAllString(s, "")
	s = reSeason.ReplaceAllStringFunc(s, func(m string) string {
		sm := reSeason.FindStringSubmatch(m)
		if n, ok := cnNum(sm[1]); ok {
			return "第" + strconv.Itoa(n) + "季"
		}
		return m
	})
	s = reSeasonE.ReplaceAllString(s, "第${1}季")
	s = strings.ReplaceAll(s, "第1季", "")
	for _, n := range noise {
		s = strings.ReplaceAll(s, n, "")
	}
	s = reASCIINoise.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return strings.ToLower(strings.TrimSpace(s))
	}
	return out
}

var generic = map[string]bool{
	"电影": true, "电影片": true, "电视剧": true, "连续剧": true, "剧集": true, "综艺": true, "动漫": true, "动画": true,
	"短剧": true, "纪录片": true, "记录片": true, "体育": true, "伦理": true, "伦理片": true, "其他": true, "全部": true,
}

var adultWords = []string{
	"伦理", "福利", "写真", "情色", "三级", "里番", "成人", "激情", "美女", "擦边", "性感", "倫理",
	"av", "无码", "有码", "麻豆", "传媒", "自拍", "偷拍", "探花", "sm", "调教", "乱伦",
	"丝袜", "制服", "口交", "自慰", "群交", "多p", "h漫", "网黄", "暗网", "黑料",
	"强奸", "迷奸", "人兽", "色情", "诱惑", "女优",
}

var normalSiteClasses = []string{
	"动作片", "喜剧片", "爱情片", "科幻片", "恐怖片", "剧情片", "战争片",
	"国产剧", "欧美剧", "大陆综艺", "国产动漫", "纪录片", "记录片",
}

// IsAdultType 判断站点分类名是否属于 18+ 成人分类。
func IsAdultType(typeName string) bool {
	lt := strings.ToLower(strings.TrimSpace(Halfwidth(typeName)))
	for _, w := range adultWords {
		if strings.Contains(lt, w) {
			return true
		}
	}
	return false
}

// IsAdultSite 根据站点的分类列表判断该站是否为成人专用站。
func IsAdultSite(classes []string) bool {
	if len(classes) == 0 {
		return false
	}
	adultHits, normalHits := 0, 0
	for _, c := range classes {
		if IsAdultType(c) {
			adultHits++
		}
		hc := strings.TrimSpace(Halfwidth(c))
		for _, n := range normalSiteClasses {
			if hc == n {
				normalHits++
				break
			}
		}
	}
	if adultHits >= 2 && normalHits == 0 {
		return true
	}
	return adultHits*5 >= len(classes)*2
}

// AdultGenre 从成人站的分类名里提取干净的小类型。
func AdultGenre(typeName string) string {
	t := strings.TrimSpace(Halfwidth(typeName))
	if parts := strings.FieldsFunc(t, func(r rune) bool { return r == '/' || r == '／' || r == '>' || r == '-' }); len(parts) > 1 {
		t = strings.TrimSpace(parts[len(parts)-1])
	}
	if generic[t] || t == CatName(CatAdult) || len([]rune(t)) > 6 {
		return ""
	}
	return t
}

// Category 根据站点分类名（type_name）和片名猜大类，并给出用于筛选的小类型。
func Category(typeName, name string) (cat, genre string) {
	t := strings.TrimSpace(Halfwidth(typeName))
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(t, w) {
				return true
			}
		}
		return false
	}
	switch {
	case IsAdultType(t):
		cat = CatAdult
	case has("预告", "花絮", "解说"):
		cat = CatOther // 预告片/花絮不是正片，别混进电影
	case has("短剧", "短劇", "爽文", "微剧", "爽剧", "漫剧", "反转", "逆袭", "霸总", "战神", "赘婿"):
		cat = CatShort
	case has("纪录", "记录", "紀錄"):
		cat = CatDoc
	case has("动漫", "动画", "番剧", "国漫", "日漫", "美漫", "卡通", "動漫", "動畫"):
		cat = CatAnime
	case has("综艺", "真人秀", "晚会", "脱口秀", "选秀", "綜藝"):
		cat = CatVariety
	case has("体育", "赛事", "篮球", "足球", "NBA", "体坛", "體育"):
		cat = CatSports
	case has("剧", "劇", "连续", "电视"):
		cat = CatTV
	case has("片", "电影", "電影", "影院", "院线", "动作", "喜剧", "爱情", "科幻", "恐怖", "剧情", "战争", "悬疑", "犯罪", "惊悚", "冒险", "奇幻", "武侠", "灾难", "古装", "历史", "传记", "歌舞", "西部", "枪战", "谍战"):
		cat = CatMovie
	case has("国产", "大陆", "内地", "香港", "港台", "台湾", "韩国", "日本", "欧美", "泰国", "海外"):
		cat = CatTV
	default:
		cat = CatOther
	}
	genre = ""
	// "电影/动作" 这种带上级分类的写法，只取最后一段
	if parts := strings.FieldsFunc(t, func(r rune) bool { return r == '/' || r == '／' || r == '>' }); len(parts) > 1 {
		t = strings.TrimSpace(parts[len(parts)-1])
	}
	if !generic[t] && t != CatName(cat) {
		genre = t
		for _, suf := range []string{"电影", "片", "剧", "劇", "动漫", "综艺", "节目"} {
			// "动作片"→"动作"，但"日剧""韩剧"这种去掉后只剩一个字的保留原样
			if strings.HasSuffix(genre, suf) && len([]rune(genre))-len([]rune(suf)) >= 2 {
				genre = strings.TrimSuffix(genre, suf)
				break
			}
		}
		if len([]rune(genre)) > 6 {
			genre = ""
		}
	}
	return cat, CanonGenre(cat, genre)
}

// 各站对地区的叫法五花八门（内地/大陆/国产、日本/日剧……），统一成一种，筛选条才干净。
var regionAlias = map[string]string{
	"国产": "国产", "内地": "国产", "大陆": "国产", "中国大陆": "国产", "华语": "国产", "国语": "国产", "中国": "国产", "国剧": "国产",
	"香港": "港台", "港": "港台", "台湾": "港台", "台": "港台", "港台": "港台", "港澳": "港台", "港剧": "港台", "台剧": "港台", "粤语": "港台", "港澳台": "港台",
	"日本": "日本", "日剧": "日本", "日": "日本", "韩国": "韩国", "韩剧": "韩国", "韩": "韩国", "日韩": "日韩",
	"欧美": "欧美", "美国": "欧美", "英国": "欧美", "美剧": "欧美", "英剧": "欧美", "欧洲": "欧美", "美": "欧美", "欧": "欧美",
	"泰国": "泰国", "泰剧": "泰国", "泰": "泰国", "马泰": "泰国",
	"海外": "海外", "其他国家": "海外", "其它": "海外",
}

var canonByCat = map[string]map[string]string{
	CatTV:      {"国产": "国产剧", "港台": "港台剧", "日本": "日剧", "韩国": "韩剧", "日韩": "日韩剧", "欧美": "欧美剧", "泰国": "泰剧", "海外": "海外剧"},
	CatAnime:   {"国产": "国漫", "港台": "港台", "日本": "日漫", "韩国": "日韩", "日韩": "日韩", "欧美": "欧美", "泰国": "海外", "海外": "海外"},
	CatVariety: {"国产": "大陆", "港台": "港台", "日本": "日韩", "韩国": "日韩", "日韩": "日韩", "欧美": "欧美", "泰国": "海外", "海外": "海外"},
}

// CanonGenre 把小类型名统一（主要是地区）。不认识的原样返回。
func CanonGenre(cat, g string) string {
	if cat == CatShort {
		// 「古装仙侠短剧」去掉「剧」后剩「古装仙侠短」：短剧分类下再去掉「短」
		if t := strings.TrimSuffix(g, "短"); t != g && len([]rune(t)) >= 2 {
			g = t
		}
		if strings.EqualFold(g, "ai") {
			g = "AI"
		}
		return g
	}
	r, ok := regionAlias[g]
	if !ok {
		return g
	}
	if m := canonByCat[cat]; m != nil {
		if v := m[r]; v != "" {
			return v
		}
	}
	return r
}

var pyArgs = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	a.Fallback = func(r rune, _ pinyin.Args) []string {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return []string{strings.ToLower(string(r))}
		}
		return nil
	}
	return a
}()

// Pinyin 返回全拼（无空格）和首字母，例如 西游记 -> xiyouji, xyj。
func Pinyin(s string) (full, initials string) {
	var fb, ib strings.Builder
	for _, syl := range pinyin.Pinyin(Halfwidth(s), pyArgs) {
		if len(syl) == 0 || syl[0] == "" {
			continue
		}
		fb.WriteString(syl[0])
		ib.WriteByte(syl[0][0])
	}
	return fb.String(), ib.String()
}

var reYear = regexp.MustCompile(`(19|20)\d{2}`)

// Year 从任意字符串里取年份。
func Year(s string) int {
	if m := reYear.FindString(s); m != "" {
		y, _ := strconv.Atoi(m)
		if y >= 1900 && y <= time.Now().Year()+2 {
			return y
		}
	}
	return 0
}

var shanghai = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return l
	}
	return time.FixedZone("CST", 8*3600)
}()

// Shanghai 返回北京时间时区。
func Shanghai() *time.Location { return shanghai }

// Time 解析采集站的 vod_time（北京时间），也接受秒级时间戳。
func Time(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "2006/01/02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, shanghai); err == nil {
			return t
		}
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 1e9 && n < 1e10 {
		return time.Unix(n, 0)
	}
	return time.Time{}
}

// Score 解析评分（0~10）。
func Score(vals ...string) float64 {
	for _, v := range vals {
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err == nil && f > 0 && f <= 10 {
			return f
		}
	}
	return 0
}

// SourceName 清洗站点名：去 emoji 和装饰符、去"影视/资源/采集/直连"等字眼。
func SourceName(s string) string {
	var b strings.Builder
	for _, r := range Halfwidth(s) {
		switch {
		case unicode.Is(unicode.Han, r), unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	out := b.String()
	for _, w := range []string{"影视", "资源", "采集", "直连", "接口", "官方"} {
		out = strings.ReplaceAll(out, w, " ")
	}
	out = strings.Join(strings.Fields(out), " ")
	if out == "" {
		return strings.TrimSpace(s)
	}
	return out
}

// Clean 去掉简介里的 HTML 标签和多余空白。
func Clean(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
			b.WriteRune(' ')
		case !in:
			b.WriteRune(r)
		}
	}
	out := b.String()
	for _, e := range [][2]string{{"&nbsp;", " "}, {"&amp;", "&"}, {"&lt;", "<"}, {"&gt;", ">"}, {"&quot;", "\""}, {"&#39;", "'"}, {"&ldquo;", "“"}, {"&rdquo;", "”"}, {"&hellip;", "…"}, {"&mdash;", "—"}} {
		out = strings.ReplaceAll(out, e[0], e[1])
	}
	return strings.Join(strings.Fields(out), " ")
}
