# 光影

给投影仪用的影视 App（极米 New Z6，安卓 8，只用遥控器操作），不是手机 App。

各个采集站、TVBox 订阅、直链清单里的片子合并成一面海报墙，不按站点分开。片库和观看记录存在服务器上，视频直接从各站播放，不经过服务器。

## 有什么

- **分类海报墙**：顶部一排大类：电影、电视剧、综艺、动漫、短剧、纪录片、体育、伦理、其他、直播。
  - 每个大类下面有小类型，再下面分「有评分 / 无评分」。
  - 有评分的按豆瓣分从高到低排；无评分的有海报的在前。
  - 伦理类不屏蔽，和其他大类一样显示。
- **详情**：海报、评分、简介、选集。
  - 分好几季（部）的片子会显示「共 6 季」，可以直接换季，比如纸牌屋、唐人街探案。
- **播放**：
  - 自动给各条线路测速，从最快的开始播。卡住或出错会自动换线路。
  - 记住看到哪一集、哪一秒，也记住每部剧的片头片尾秒数。
- **搜索**：顶部右边的「搜索」。用遥控器输片名首字母（西游记输 XYJ）或全拼，边输边出结果。
- **直播**：分 央视 / 卫视 / 地方 / 港澳台 / 国际 / 其他。
  - 左边选台，右边出画面，按确认全屏。
  - 全屏时上下键换台，左右键换线路，返回键回到列表。
- **我的**：继续观看、收藏、检查更新。
- **App 内更新**：打开时自动检查新版本，确认后下载安装，配对和记录都保留。
- **闪退上报**：万一闪退，下次打开时会自动把出错位置发到服务器（只有出错信息）。

## 在投影上安装和更新

- **第一次安装**：把 APK 拷进 U 盘，文件名后缀改成 `.apk1`，否则极米的文件管理里看不到。在投影上打开安装。
- **配对**：第一次打开要输 6 位配对码。在服务器上运行下面的命令生成，10 分钟内有效：
  ```bash
  sudo /opt/projector-tv/tv.sh pair
  ```
- **以后更新**：不用再拷 U 盘。打开光影会提示「发现新版本」，点「立即更新」就行。第一次更新时，系统会要求允许光影安装应用。

## 自己加资源

把资源文件放进 `新资源/` 文件夹（第一次运行脚本时会自动建好），然后在项目文件夹里运行：

```bash
./加资源.sh
```

也可以直接给网址，一次可以写多个：

```bash
./加资源.sh https://某个采集站/api.php/provide/vod
```

能加的资源：

- **直链清单 TXT**：像 `电影天堂采集DY.txt` 那种，「分类,#genre#」下面一行一个「片名,m3u8 地址」。
- **任何写着网址或域名的文字**：苹果CMS 采集站接口、TVBox 配置订阅、直播 m3u / txt 列表地址。只有一个域名也行，服务器会自己去试常见的接口路径。

服务器会自动去重，逐个验证能不能播，能用的才加进片库或直播，最后打印一份报告。导入过的文件会挪到 `新资源/已导入/`。新加的片子会自动生成拼音和首字母，导入后马上能搜到。

大清单可能要导几十分钟。中途关掉窗口不影响服务器继续导入，之后运行下面这条看结果：

```bash
./加资源.sh 报告
```

用户自己的资源文件（根目录的 `*.txt` 和 `新资源/`）不进仓库。

## 服务器自动做的事

- 每天北京时间 4 点：
  - 重新拉 TVBox 订阅，发现新站点就验证后加入；
  - 各站增量采集新片和新集；
  - 重新拉直播列表，逐台试线路，每台最多留 6 条能播的，按打开速度排序。
- 一直在后台慢慢补豆瓣评分（每 8~12 秒查一部，被限流就暂停）。
- 每天 3:30 备份数据库到 `/var/backups/projector-tv`。

## 服务器常用命令

都在服务器上运行，以服务的身份执行：

| 命令 | 作用 |
| --- | --- |
| `sudo /opt/projector-tv/tv.sh pair` | 生成配对码 |
| `sudo /opt/projector-tv/tv.sh import 文件...` | 导入资源（`加资源.sh` 就是调用它） |
| `sudo /opt/projector-tv/tv.sh refresh` | 马上跑一次每日刷新 |
| `sudo /opt/projector-tv/tv.sh live` | 马上重新检测直播线路 |
| `sudo /opt/projector-tv/tv.sh report` | 看最近一次报告 |
| `sudo /opt/projector-tv/tv.sh stats` | 片库统计 |

服务名是 `projector-tv`，日志用 `journalctl -u projector-tv` 看。

## 构建和发布

本机不装 Go、JDK 和安卓 SDK，构建都在 GitHub Actions 里做。每次推送到 `main` 都会跑：

- **server**：`go vet`、`go test`，打出服务器安装包 `tv-server-bundle`。
- **android**：单测，用固定签名打出 `app.apk` 和 `latest.json`（产物名 `app`），以及演示版 `app-demo`。
- **screens**：在安卓 8.0 电视模拟器里用遥控器按键走一遍各个页面，截图作为产物 `screens`。脚本是 `android/ci/screens.sh`。
  - 演示版不连服务器，用 `android/app/src/demo/assets/demo/` 里打包好的真实接口数据。

部署服务器：

1. 下载 `tv-server-bundle`，拷到服务器。
2. 在服务器上运行 `sudo bash install.sh`。可以重复运行，建表脚本会自动补新表和新索引。

发布新版 App：

1. 下载 `app`，把 `latest.json` 里的 `notes` 改成看得懂的更新说明。
2. 把 `app.apk` 和 `latest.json` 一起拷到服务器。
3. 运行 `sudo /opt/projector-tv/publish-apk.sh <目录>`。投影下次打开就会提示更新。

版本号在 `android/app/build.gradle.kts`（`versionCode` / `versionName`），每次发布都要加一。

## 目录

```
server/                      服务器（Go + PostgreSQL）
  cmd/tv-server/             入口和子命令（serve / import / refresh / live / pair …）
  internal/sources/          资源导入、站点验证、每日刷新、直播检测
  internal/cms/              苹果CMS 接口（JSON / XML）
  internal/tvbox/            TVBox 配置订阅解析
  internal/txtlist/          直链清单 TXT 解析
  internal/livelist/         直播列表解析、分组、排序
  internal/catalog/          片库：合并同一部片、采集
  internal/norm/             片名归一、大类和类型映射、拼音、季数
  internal/douban/           豆瓣评分补全
  internal/httpapi/          给 App 的接口
  internal/db/schema.sql     建表脚本
  deploy/                    安装、备份、发布 APK 的脚本和 systemd 服务
android/                     投影 App（Kotlin，View + leanback）
  app/src/main/…/ui/         各个页面：分类墙、详情、播放、搜索、直播、我的、配对
  app/src/main/…/play/       线路测速
  app/src/main/…/update/     App 内更新
  app/src/demo/              演示版（模拟器走查用的打包数据）
  ci/screens.sh              模拟器遥控器走查脚本
加资源.sh                     手动添加资源
.github/workflows/ci.yml     CI
```

## 不支持的

- TVBox 的 `type 3` 爬虫站：要在投影上执行下载来的代码，不安全，只在报告里计数。
- 手机 App 和网页后台。
