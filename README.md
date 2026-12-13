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

## 自己从零搭一套（给别人用）

需要三样东西：

- **一台 Linux 服务器**：Ubuntu 22.04 / 24.04 或 Debian 12，有 systemd，2 核 2G 内存、40G 硬盘够用。云服务器、家里的旧电脑、NAS 里的虚拟机都行，投影能连到它就行（公网或同一个局域网）。
- **一台装了 [Docker](https://docs.docker.com/get-docker/) 的电脑**：用来构建，Linux、macOS 直接用，Windows 在 WSL2 里用。不用装 JDK、安卓 SDK、Go。
- **投影或电视盒子**：安卓 5.0 及以上，详见下面的「兼容性」。

所有构建都用 `构建.sh`，在项目目录里运行。不带参数运行会列出全部用法。

### 1. 拿代码

```bash
git clone https://github.com/wenpengx/projector-tv.git
cd projector-tv
```

仓库现在是私有的：别人要先被加为协作者才能 clone，或者直接把项目文件夹打包发给他。

### 2. 构建并安装服务器

```bash
./构建.sh 服务器
```

打好的安装包在 `dist/server/`，同样内容的压缩包是 `dist/光影服务器-amd64.tar.gz`。服务器是 ARM 的（比如树莓派、ARM 云主机），就换成 `./构建.sh 服务器 arm64`。

把压缩包拷到服务器上，解压，进 `server` 目录运行：

```bash
sudo PUBLIC_IP=服务器地址 bash install.sh
```

服务器地址填投影能连到的那个：公网 IP、局域网 IP（如 `192.168.1.10`）或域名都行。不写 `PUBLIC_IP` 时，脚本会自己查，查不到会问你。

装完最后会打印两样东西：服务器地址和「证书公钥指纹」（`sha256/…`），还会打印下一步打 App 用的完整命令。服务器用自签证书，App 只认这个指纹，所以 App 要按你的服务器单独打。

以后升级服务器：重新构建，把新的安装包拷过去，再运行一次 `sudo bash install.sh`。数据库、配置和证书都不动。

### 3. 构建投影 App

用上一步打印的地址和指纹：

```bash
./构建.sh app https://服务器地址 sha256/证书指纹
```

第一次运行要准备安卓构建环境（下载约 1GB），之后就快了。打好的 App 在 `dist/`：

- `光影-版本.apk`：普通安装包。
- `光影-版本.apk1`：同一个文件，给极米 U 盘安装用。
- `dist/app/`：发布 App 内更新用。

签名文件是 `android/app/release.keystore`，仓库里已经有一个。没有的话脚本会自动生成一个。以后的版本必须用同一个签名文件才能覆盖安装，请保管好。

国内网络慢可以加 `CN_MIRROR=1`，依赖会走国内镜像。Docker Hub 拉不下来，再加 `DOCKER_MIRROR=镜像地址`：

```bash
CN_MIRROR=1 DOCKER_MIRROR=docker.m.daocloud.io ./构建.sh app https://服务器地址 sha256/证书指纹
```

### 4. 装到投影上

两种办法，任选一种：

- **网络安装（推荐）**：先在投影上打开 ADB 调试。一般在「设置 → 关于」里连点版本号几次进入开发者模式，再打开「ADB 调试 / 网络调试」，各品牌菜单名字不一样。然后在电脑上运行：
  ```bash
  ./构建.sh 安装 投影IP
  ```
  第一次连接时，投影上会弹「允许调试吗」，用遥控器选允许。脚本会先检查投影的安卓版本，装好后直接打开 App。
- **U 盘安装**：
  ```bash
  ./构建.sh U盘 /media/你的用户名/U盘名
  ```
  这条命令会把 `.apk` 和 `.apk1` 各拷一份进 U 盘，在投影的文件管理里点开安装。极米投影看不到 `.apk`，就点 `.apk1`。

### 5. 配对、加资源

- 投影第一次打开要输配对码。在服务器上运行 `sudo /opt/projector-tv/tv.sh pair` 生成。
- 加资源用 `加资源.sh`（见下面「自己加资源」）。用的是自己的服务器，就在前面加上登录方式：
  ```bash
  TV_SERVER=用户名@服务器地址 ./加资源.sh
  ```
  需要 ssh 登录这台服务器并能用 sudo。要指定 ssh 密钥，就再加 `TV_SSH_KEY=密钥路径`。

### 6. 发布 App 更新

1. 改代码后，把 `android/app/build.gradle.kts` 里的 `versionCode` 加一。
2. 重新运行 `./构建.sh app …`。
3. 把 `dist/app/` 拷到服务器，运行 `sudo /opt/projector-tv/publish-apk.sh 那个目录`。

投影下次打开光影就会提示更新。更新说明可以写在 `dist/app/latest.json` 的 `notes` 里。

## 兼容性

| 方面 | 支持情况 |
| --- | --- |
| 安卓版本 | 5.0（API 21）及以上。4.4 及更老的系统装不了，`./构建.sh 安装` 会提前提示。 |
| 芯片 | 纯 Kotlin / Java，没有 native 库，ARM、ARM64、x86 的投影和盒子都能装。 |
| 分辨率和密度 | 界面统一按横向 960dp 排版。720p、1080p、4K 都一样，不管系统报的 dpi 是多少，字和海报看起来一样大，不会有的投影特别大、有的特别小。 |
| 遥控器 | 只用方向键、确认、返回、菜单。直播还支持频道加减键，配对支持数字键。不需要触屏和鼠标。 |
| 播放 | 硬解码器打不开某个流时，会自动换用其他解码器。线路会自动测速，播不了就自动换。http 和 https 的流都能播，安卓 9 起系统默认禁止 http，App 里已经放开。 |
| App 内更新 | 安卓 8 及以上第一次更新时，系统会要求允许光影「安装未知应用」。安卓 5 到 7 要在系统设置里打开「未知来源」。安卓 5、6 的安装方式不一样，已经单独处理。 |
| 极米 | U 盘里的 `.apk` 在极米的文件管理里不显示，要用 `.apk1`。 |
| 已知限制 | 极少数只支持 TLS 1.3 的片源，在安卓 9 及以下打不开，会自动换其他线路。 |

每次推送，CI 都会在三个电视模拟器上用遥控器按键走一遍全部页面并截图：

- 安卓 5.0：720p，低密度 160dpi，模拟老投影；
- 安卓 8.0：1080p，和极米 New Z6 一样；
- 安卓 11：1080p，高密度 240dpi，模拟新投影。

构建时还会检查代码有没有用到安卓 5.0 没有的系统接口，用到了就让构建失败，免得装到老投影上闪退。

## 在投影上安装和更新

下面是已经搭好的这套（极米 New Z6）的用法。

- **第一次安装**：用 `./构建.sh 安装 投影IP` 网络安装。或者把 APK 拷进 U 盘，文件名后缀改成 `.apk1`，否则极米的文件管理里看不到，再在投影上打开安装。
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

## 构建和发布（CI）

自己电脑上用 `构建.sh` 就能构建，见上面「自己从零搭一套」。

仓库也会在 GitHub Actions 里构建：每次推送到 `main` 都会跑下面这些任务。

- **server**：`go vet`、`go test`（连真实的 PostgreSQL），打出服务器安装包 `tv-server-bundle`。
- **android**：检查有没有用到老安卓没有的接口，用固定签名打出 `app.apk` 和 `latest.json`（产物名 `app`），以及演示版 `app-demo`。
- **docker-build**：用 `构建.sh` 按别人在自己电脑上的方式构建一遍（服务器 amd64 和 arm64，加上 App），确保这条路一直能用。
- **screens**：在安卓 5.0、8.0、11 三个电视模拟器里，用遥控器按键走一遍各个页面。截图在产物 `screens-api21`、`screens-api26`、`screens-api30` 里，脚本是 `android/ci/screens.sh`。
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
构建.sh                       用 Docker 构建服务器和 App、装到投影、拷 U 盘
docker/android.Dockerfile    App 的构建环境（JDK + 安卓 SDK + Gradle + adb）
加资源.sh                     手动添加资源
.github/workflows/ci.yml     CI
```

## 不支持的

- TVBox 的 `type 3` 爬虫站：要在投影上执行下载来的代码，不安全，只在报告里计数。
- 手机 App 和网页后台。
