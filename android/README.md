# android — 工具箱安卓版（Kotlin + Jetpack Compose）

原生安卓 App，单 module（`app/`），`minSdk 26 / target 35`，包含「局域网快传」「AI 生图」两个工具，
以及基于 GitHub Releases 的应用内自动更新。

## 环境

- JDK 17+（本机 Temurin 21）
- Android SDK：`platforms;android-35`、`build-tools;35.0.0`（`ANDROID_HOME` 默认读 `~/Library/Android/sdk`）
- Gradle 用仓库自带的 `./gradlew`（8.11.1），AGP 8.7.3 / Kotlin 2.0.21

```bash
export ANDROID_HOME="$HOME/Library/Android/sdk"
export JAVA_HOME="$HOME/Library/Java/JavaVirtualMachines/temurin-21/Contents/Home"

./gradlew :app:testDebugUnitTest        # 纯逻辑单测（版本比较、链接规范化、文件名清洗、尺寸计算）
./gradlew :app:assembleDebug            # 调试包
./gradlew :app:assembleRelease          # 签名正式包 → app/build/outputs/apk/release/app-release.apk
```

## 签名（重要）

- `keystore/toolbox-release.jks` + `keystore.properties` 都在 `.gitignore` 里，**不进版本库，务必自行备份**。
- 后续版本必须用同一份 keystore 签名，否则手机上无法覆盖安装（签名不一致）。
- keystore 丢失后只能换 applicationId 或让用户卸载重装；`applicationId = com.toolbox.mobile` 不要改。
- 发版前改 `app/build.gradle.kts` 的 `versionCode`（必须递增）与 `versionName`。

## 应用内自动更新（GitHub Releases）

`app/src/main/java/com/toolbox/mobile/updater/Updater.kt`：

1. 匿名请求 `https://api.github.com/repos/1263229887/toolbox-desktop/releases?per_page=30`
   （不用 `/releases/latest`，因为同一仓库里还有桌面端/插件清单发布，会顶掉最新）。
2. 从列表里找**第一个**满足条件的 release：`tag_name` 以 `android-` 开头，或附件里带 `.apk`。
   版本号取 `android-v0.2.0` → `0.2.0`（也兼容 `v0.2.0`），与 `BuildConfig.VERSION_NAME` 按点分段比较。
3. 有新版时首页「版本」卡片出现提示 →「下载并安装」：优先取该 release 的 `.apk` 资产
   （没有 apk 资产时退到打开发布页）。下载先直连 GitHub，失败自动改走 `https://gh-proxy.com/` 镜像再下一次。
4. 下载落到 `cache/updater/`，用 `FileProvider` 调系统安装器；Android 8+ 首次需要用户在系统设置里
   允许「安装未知应用」，应用会跳转过去，返回后再点一次「安装更新」即可。
5. 首页启动/回到首页时静默查更新，6 小时内不重复请求（匿名 GitHub API 限流 60 次/小时/IP）。

### 发版步骤

```bash
# 1) 改版本号：app/build.gradle.kts 里 versionName / versionCode
# 2) 构建
./gradlew :app:assembleRelease
# 3) 复制并按约定命名（与 Updater 解析规则对齐）
cp app/build/outputs/apk/release/app-release.apk android/dist/toolbox-android-0.2.0.apk

# 4) 在 GitHub 建 Release：tag 用 android-v0.2.0，上传 toolbox-android-0.2.0.apk 作为资产
#    （有 gh CLI 的话）
gh release create android-v0.2.0 android/dist/toolbox-android-0.2.0.apk \
  -t "工具箱 Android 0.2.0" -n "变更说明"
```

> 或者把 APK 挂到任意 `android-*` 的 release 上都可以；其它 tag（如 `registry`）不会被当成安卓更新。

## 代码结构

- `ui/home/HomeScreen.kt` — 工具分组 + 版本/更新卡片
- `ui/transfer/TransferScreen.kt` — 局域网快传：扫码（CameraX + ML Kit bundled）/ 粘贴链接 → 1.5s 轮询 `messages` → 文字、相册选图/视频（Photo Picker）、任意文件（OpenMultipleDocuments）走 multipart 上传 → 图片全屏查看、保存到相册
- `ui/imagegen/ImagegenScreen.kt` — AI 生图：服务配置 → 描述/风格 → 参考图 → 模型 → 比例/清晰度/数量 → 输出设置 → 结果与本次结果网格
- `net/Http.kt`、`data/*`、`util/Album.kt`（保存到系统相册，Android 10+ MediaStore / 9- 公共 Pictures）
- `updater/Updater.kt` — 更新检查、下载、调起安装器

## 与桌面端的协议依赖

- 快传：与桌面端 `transfer.go` 完全同协议（`messages` / `message` / `upload?name=` / `file/{id}`）；
  `upload` 走 `multipart/form-data`（桌面端 `upload` 已兼容 multipart）。`AndroidManifest` 打开了
  `usesCleartextTraffic="true"`，因为要访问 `http://192.168.x.x:端口`。
- 生图：与桌面端同一工坊接口（`/api/public-models` JSON、`/api/public-image` 无参考图走 urlencoded、
  有参考图走 multipart `images`）。访问地址与 API 密钥只存本机 SharedPreferences，不读桌面端 `secrets.json`。
