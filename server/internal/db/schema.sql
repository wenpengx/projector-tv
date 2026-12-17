-- 每条语句以 ";\n\n" 分隔，启动时逐条执行（可重复执行）。

CREATE TABLE IF NOT EXISTS sources (
  id            serial PRIMARY KEY,
  key           text UNIQUE NOT NULL,
  kind          text NOT NULL,                 -- cms / txt
  name          text NOT NULL,
  url           text NOT NULL,
  format        text NOT NULL DEFAULT '',      -- json / xml
  origin        text NOT NULL DEFAULT '',      -- 从哪来的（文件名 / 订阅地址）
  status        text NOT NULL DEFAULT 'new',   -- ok / dead / dup / noplay
  note          text NOT NULL DEFAULT '',
  fingerprint   text NOT NULL DEFAULT '',
  latency_ms    int NOT NULL DEFAULT 0,
  total         int NOT NULL DEFAULT 0,        -- 站点自报的影片数
  page_count    int NOT NULL DEFAULT 0,
  crawl_page    int NOT NULL DEFAULT 0,        -- 全量采集进行到第几页
  full_done     boolean NOT NULL DEFAULT false,
  fail_count    int NOT NULL DEFAULT 0,
  enabled       boolean NOT NULL DEFAULT true,
  last_checked  timestamptz,
  last_crawled  timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS subscriptions (
  id            serial PRIMARY KEY,
  url           text UNIQUE NOT NULL,
  kind          text NOT NULL,                 -- tvbox / live
  name          text NOT NULL DEFAULT '',
  origin        text NOT NULL DEFAULT '',
  status        text NOT NULL DEFAULT 'new',   -- ok / dead
  note          text NOT NULL DEFAULT '',
  last_fetched  timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS titles (
  id            bigserial PRIMARY KEY,
  merge_key     text UNIQUE NOT NULL,
  norm          text NOT NULL,
  douban_id     bigint NOT NULL DEFAULT 0,
  cat           text NOT NULL,
  title         text NOT NULL,
  year          int NOT NULL DEFAULT 0,
  genre         text NOT NULL DEFAULT '',
  area          text NOT NULL DEFAULT '',
  lang          text NOT NULL DEFAULT '',
  director      text NOT NULL DEFAULT '',
  actors        text NOT NULL DEFAULT '',
  description   text NOT NULL DEFAULT '',
  poster        text NOT NULL DEFAULT '',
  score         real NOT NULL DEFAULT 0,
  remarks       text NOT NULL DEFAULT '',
  episodes      int NOT NULL DEFAULT 0,
  pinyin        text NOT NULL DEFAULT '',
  initials      text NOT NULL DEFAULT '',
  source_count  int NOT NULL DEFAULT 0,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS titles_cat_updated ON titles (cat, updated_at DESC);

CREATE INDEX IF NOT EXISTS titles_cat_genre_updated ON titles (cat, genre, updated_at DESC);

CREATE INDEX IF NOT EXISTS titles_norm_cat ON titles (norm, cat);

CREATE INDEX IF NOT EXISTS titles_douban ON titles (douban_id) WHERE douban_id > 0;

CREATE INDEX IF NOT EXISTS titles_initials ON titles (initials text_pattern_ops);

CREATE INDEX IF NOT EXISTS titles_pinyin ON titles (pinyin text_pattern_ops);

CREATE INDEX IF NOT EXISTS titles_updated ON titles (updated_at DESC);

CREATE TABLE IF NOT EXISTS title_sources (
  source_id     int NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
  vod_id        text NOT NULL,
  title_id      bigint NOT NULL REFERENCES titles(id) ON DELETE CASCADE,
  name          text NOT NULL DEFAULT '',
  remarks       text NOT NULL DEFAULT '',
  episodes      int NOT NULL DEFAULT 0,
  play          text NOT NULL,                 -- JSON: [{"f":"线路","e":[{"n":"第1集","u":"..."}]}]
  vod_time      timestamptz,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (source_id, vod_id)
);

CREATE INDEX IF NOT EXISTS title_sources_title ON title_sources (title_id);

CREATE TABLE IF NOT EXISTS history (
  title_id      bigint PRIMARY KEY REFERENCES titles(id) ON DELETE CASCADE,
  ep_index      int NOT NULL DEFAULT 0,
  ep_name       text NOT NULL DEFAULT '',
  position_ms   bigint NOT NULL DEFAULT 0,
  duration_ms   bigint NOT NULL DEFAULT 0,
  source_id     int NOT NULL DEFAULT 0,
  updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS favorites (
  title_id      bigint PRIMARY KEY REFERENCES titles(id) ON DELETE CASCADE,
  seen_episodes int NOT NULL DEFAULT 0,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS skips (
  title_id      bigint PRIMARY KEY REFERENCES titles(id) ON DELETE CASCADE,
  intro_s       int NOT NULL DEFAULT 0,
  outro_s       int NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS live_channels (
  id            serial PRIMARY KEY,
  key           text UNIQUE NOT NULL,
  grp           text NOT NULL,
  name          text NOT NULL,
  logo          text NOT NULL DEFAULT '',
  urls          text NOT NULL,                 -- JSON 数组
  sort          int NOT NULL DEFAULT 0,
  updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS douban_hot (
  kind          text NOT NULL,
  rank          int NOT NULL,
  douban_id     bigint NOT NULL,
  title         text NOT NULL,
  rate          real NOT NULL DEFAULT 0,
  title_id      bigint,
  fetched_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, rank)
);

CREATE TABLE IF NOT EXISTS reports (
  id            serial PRIMARY KEY,
  kind          text NOT NULL,
  body          text NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS titles_norm_trgm ON titles USING gin (norm gin_trgm_ops);

CREATE INDEX IF NOT EXISTS titles_title_trgm ON titles USING gin (title gin_trgm_ops)
;

CREATE TABLE IF NOT EXISTS devices (
  token_hash    text PRIMARY KEY,
  name          text NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_seen     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS pair_codes (
  code          text PRIMARY KEY,
  expires_at    timestamptz NOT NULL
);

-- 豆瓣补全：查过的打上时间；没查过的按更新时间先后慢慢查
ALTER TABLE titles ADD COLUMN IF NOT EXISTS douban_checked_at timestamptz;

CREATE INDEX IF NOT EXISTS titles_douban_todo ON titles (updated_at DESC) WHERE douban_checked_at IS NULL;

-- 按豆瓣 ID 合并掉的重复片：旧的合并键指向保留下来的那条，以后采集到同一部不会再拆开
CREATE TABLE IF NOT EXISTS title_alias (
  merge_key     text PRIMARY KEY,
  title_id      bigint NOT NULL REFERENCES titles(id) ON DELETE CASCADE
);

-- 海报墙：有海报的排前面，没海报的（多是直链清单里的）排后面
CREATE INDEX IF NOT EXISTS titles_wall ON titles (cat, (poster = ''), updated_at DESC);

CREATE INDEX IF NOT EXISTS titles_wall_genre ON titles (cat, genre, (poster = ''), updated_at DESC);

DROP INDEX IF EXISTS titles_cat_updated;

DROP INDEX IF EXISTS titles_cat_genre_updated;

-- 海报墙：小类型下面分「有评分」（分数高到低）和「无评分」（有海报的在前，再按更新时间）
CREATE INDEX IF NOT EXISTS titles_rated_cat ON titles (cat, score DESC, updated_at DESC) WHERE score > 0;

CREATE INDEX IF NOT EXISTS titles_rated_genre ON titles (cat, genre, score DESC, updated_at DESC) WHERE score > 0;

CREATE INDEX IF NOT EXISTS titles_unrated_cat ON titles (cat, (poster = ''), updated_at DESC) WHERE score = 0;

CREATE INDEX IF NOT EXISTS titles_unrated_genre ON titles (cat, genre, (poster = ''), updated_at DESC) WHERE score = 0;

DROP INDEX IF EXISTS titles_wall;

DROP INDEX IF EXISTS titles_wall_genre;

-- App 闪退记录（下次打开时上报）
CREATE TABLE IF NOT EXISTS crashes (
  id          bigserial PRIMARY KEY,
  version     text NOT NULL DEFAULT '',
  body        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);

-- 详情页找同系列各季（norm 前缀匹配）
CREATE INDEX IF NOT EXISTS titles_norm_prefix ON titles (cat, norm text_pattern_ops);

-- 站点是否为成人/18+ 专用站（为 true 时该站全部影片归入 adult 分类）
ALTER TABLE sources ADD COLUMN IF NOT EXISTS adult boolean NOT NULL DEFAULT false
