# loft · 品牌

[English](README.md) · [Русский](README_ru.md) · **中文**

编译与运行：[docs/guide_zh.md](../guide_zh.md)。协议：[docs/protocol_zh.md](../protocol_zh.md)。

标志由字母 L、屋顶和窗户组成。隧道连接成功时，窗户亮起。

静态标志和托盘图标使用纯色填充。只有应用图标和标志动画中的窗口可以带有柔和的光晕。

## 色板

| Token | Hex | 用法 |
|-------|-----|-----|
| Ink | `#1A1714` | 应用图标底，浅底上的标志 |
| Stone | `#B7A99A` | 深色应用图标中的字母 L |
| Copper | `#C67B3A` | Windows 安装程序图标中的包装盒 |
| Lamp | `#E8B84A` | 窗口，已连接 |
| Lamp hi | `#F3D27A` | 应用图标上的窗口高光 |
| Snow | `#F3EDE4` | 深底上的标志，深底上的托盘 |
| Paper | `#E8DFD2` | 字段、预览 |
| Mute | `#8A7E72` | 说明文字 |

## 字体

Avenir Next 是 Adrian Frutiger 和 Akira Kobayashi 设计的人文主义无衬线字体（Linotype，2004 年）。小写字母“o”的圆形轮廓与标志中的窗户相呼应。

| 角色 | 字重 | 规则 |
|------|-----|------|
| 字标与组合标志 | Demi 600 | 小写 `loft`，字距 −0.04em |
| 标语 | Regular 400 | *Loft Overlay For TLS*，每个单词首字母大写，字距 −0.02em |
| UI 标题 | Demi 600 | 按句子大小写规则排版，字距 −0.02em |
| 按钮、标签 | Medium 500 | 不用全大写，短状态除外 |
| 正文、文档 | Regular 400 | 行高 1.45 |
| 代码、密钥 `lt_…` | SF Mono / Menlo / Consolas | 从不用 Avenir |

组合标志中不使用 Ultra Light、Heavy 或斜体。

栈：`"Avenir Next", Avenir, "Helvetica Neue", "Segoe UI", ui-sans-serif, system-ui, sans-serif`。

macOS 自带 Avenir Next，支持西里尔字母。要在 Windows 上保持相同的字标外观，请安装该字体或将字标转换为 SVG 轮廓。

## 动画

[查看动画集](https://a3app.github.io/loft/brand/animations/?lang=zh)，也可以在本地打开 [animations/index.html](animations/index.html)。每个 SVG 都能独立使用。系统开启“减少动态效果”时，直接显示完整标志。

- **[短线](animations/short-lines.svg)** 用于面板启动。每轮动画持续 2.58 秒。面板就绪后立即打开，无需等待动画结束。
- 另外四个设计草案为[一笔成形](animations/one-stroke.svg)、[建筑制图](animations/blueprint.svg)、[接通](animations/contact.svg)和[一个字节](animations/one-byte.svg)。

## 文件

| 文件 | 用途 |
|------|-----|
| `svg/loft-mark.svg` | 协议、站点 |
| `svg/loft-lockup.svg` | 标志 + 单词 *loft* |
| `svg/loft-lockup-readme.svg` / `png/loft-lockup-readme.png` | README：社交媒体预览图中的组合标志（裁剪版）+ *Loft Overlay For TLS* |
| `png/type-specimen.png` | 字体表 |
| `svg/loft-og.svg` / `png/github-social-preview.png` | GitHub social preview 1280×640. Settings → General → Social preview |
| `png/a3-github-avatar.png` | GitHub 头像 a3app（A³，2048×2048）。Settings → Profile picture |
| `svg/a3-mark.svg` | A³ 出品标志，Avenir Next 未转曲 |
| `svg/a3-heart.svg` | 像素心 7×6，loft 灯 |
| `svg/a3-colophon.svg` | `Made with love` + 心 + `by A³` |
| `png/a3-colophon.png` | “关于”窗口中的署名设计稿 |
| `svg/loft-icon.svg` | 应用图标（深色） |
| `svg/loft-icon-light.svg` | 浅底上的图标 |
| `svg/loft-favicon.svg` | 32px |
| `svg/loft-menubar-template.svg` | macOS `NSStatusItem` 模板 |
| `app/loft.icns` | macOS bundle |
| `windows/loft.ico` | Windows 应用：`loft.exe`、安装程序、快捷方式。16–256 px，16 px 来自像素网格 |
| `windows/loft-setup.ico` | 安装程序 `loft-windows-*-setup.exe`：铜色包装盒，正面是点亮的标志 |
| `windows/loft-service.ico` | 服务 `loft-service.exe`：应用图标 + 墨色圆标上的灯光色齿轮 |
| `windows/loft-core.ico` | `loft-core.exe`：应用图标 + 墨色圆标上的灯光色 ⇄ 箭头 |
| `windows/loft-file.ico` | 资源管理器中的 `.loft` 文件：纸张加点亮的标志 |
| `windows/loft-tray{,-off,-err}.ico` | Windows 托盘资源：已连接、已断开、错误（窗口 `#E24B4B`） |
| `windows/loft-tray-light{,-off,-err}.ico` | 同上，墨色主体，用于浅色任务栏 |
| `windows/store/` | MSIX 资源：`Square44x44Logo`（targetsize + unplated）、`Square71x71`、`Square150x150`、`Wide310x150`、`Square310x310`、`StoreLogo`、`SplashScreen`，缩放 100–400 |
| `tray/loft-tray-16.png` | Windows 通知区域，已连接 |
| `tray/loft-tray-off-16.png` | Windows 通知区域，已断开 |
| `tray/loft-tray{,-light}{,-off,-err}-{16,20,24,32}.png` | 全部托盘状态，100 / 125 / 150 / 200 %，由 `tray.c` 读取 |
| `menubar/loftTemplate.png`（`@2x` `@3x`） | macOS 菜单栏，已连接 |
| `menubar/loftTemplate-off-*.png` | macOS 菜单栏，已断开 |

## 规则

1. 屋顶只覆盖字母 L 的竖笔，横笔向右延伸。
2. ≤16px 用 `generate.py` 里的 `PIX16` 网格。不要从 1024 缩小。
3. macOS 菜单栏图标使用带 Alpha 通道的黑色模板图像，由系统着色。
4. Windows 托盘图标在深色任务栏上使用 **snow + lamp**，在浅色任务栏上使用 **ink + lamp**（`loft-tray-light*`）。Windows 7 和未提供主题设置的任务栏使用带状态灯的铜色轮廓图标。
5. 已连接时窗口亮起。已断开：同一个 L，窗口灭（macOS：不挖空）。
6. 单词 *loft* 小写，Avenir Next Demi，字距 −0.04em。
7. 标语是递归缩写 *Loft Overlay For TLS*（LOFT）。每个单词首字母大写。字标仍使用小写 `loft`。
8. 作者署名保留英文。在“Made with love”和“by A³”之间放置一个 7 × 6 像素的心形图案，颜色为 Lamp。A³ 是作者标志。

在 `docs/brand` 目录中运行 `python3 generate.py` 可重新生成图像。若只需 Windows 图标，请运行 `python3 generate.py windows`，无需安装 Chrome。
