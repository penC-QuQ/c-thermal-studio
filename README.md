<div align="center">

<img src="resources/icon.png" width="120" alt="C-thermal Studio" />

<h1>C-thermal Studio</h1>

<p><strong>C-thermal 热成像相机的 Windows 桌面工作台</strong></p>

<p>实时热成像 · 专业测温分析 · 相册管理 · 固件升级</p>

<p><a href="https://go.dev"><img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27" /></a> <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/UI-MyGo%20Native-7C5CFF?style=flat-square" alt="MyGo Native UI" /></a> <img src="https://img.shields.io/badge/Platform-Windows%2010%2B-0078D4?style=flat-square&logo=windows&logoColor=white" alt="Windows 10+" /> <img src="https://img.shields.io/badge/CGO-disabled-3FB950?style=flat-square" alt="CGO disabled" /> <img src="https://img.shields.io/badge/Release-0.4.1-F0883E?style=flat-square" alt="Release 0.4.1" /></p>

</div>

---

**C-thermal Studio** 是面向 **C-thermal** 热成像相机（AT32F435 + MLX90640）的 PC 端配套应用。它把屏幕镜像、虚拟遥控、参数配置、实时热像、温度分析、SD 卡相册、串口日志与固件升级收进同一个窗口，让这台 32×24 的热成像相机在电脑上真正好用。

应用以 **纯 Go + MyGo Native UI** 构建：零 CGO、零 WebView、零 Node.js，原生 GPU 渲染，启动迅速，打包后即可单文件分发。

## 架构

C-thermal Studio 以一条清晰的链路贯穿原生界面、协议解析与 USB 硬件。核心取流与升级路径如下，四条 USB 通道的分工见后文。

```mermaid
flowchart LR
    subgraph DEVICE["C-thermal 相机"]
        FW["应用固件"]
        BL["UF2 Bootloader"]
    end

    subgraph STUDIO["C-thermal Studio"]
        UI["MyGo Native UI<br/>八个功能页"]
        APP["应用层<br/>连接状态机 · 抓屏 · 参数缓存"]
        PROTO["AA55 协议层<br/>设备客户端 · 编解码"]
        TRANS["WinUSB 传输层<br/>EP0 会话心跳"]
        UVC["Media Foundation<br/>UVC 取流与录制"]
    end

    UI --> APP
    APP --> PROTO --> TRANS
    APP --> UVC
    TRANS <-->|控制与数据| FW
    UVC <-->|32×24 热成像流| FW
    TRANS -.->|UF2 升级| BL
```

| 层面 | 选型 |
|---|---|
| 语言 | Go 1.27（`CGO_ENABLED=0`） |
| 桌面 UI | MyGo Native UI v0.10.0，Direct3D 原生渲染 |
| 设备通信 | WinUSB · UVC · USB 大容量存储 · CDC ACM |
| 系统接口 | `golang.org/x/sys/windows` 直接调用 WinUSB / SetupAPI / Win32 |
| 图像处理 | 自研 RGB565 / YUY2 / NV12 / RGB32 解码，BMP / PNG / JPG |
| 发布形态 | `mygo build` 生成 Windows 安装包与单文件应用 |

### 设备通道

C-thermal 是一台 AT32F435 + MLX90640 的 32×24 热成像相机，USB 复合设备标识为 `VID 0xFFE7 / PID 0x0721`，对外提供四条通道：

| 通道 | 作用 |
|---|---|
| **WinUSB** | `AA55` 协议控制与数据：PING、按键模拟、参数读写、屏幕截取、原始温度、重启 |
| **UVC** | 32×24 YUY2 免驱视频流，用于实时热成像预览 |
| **USB 大容量存储** | App 模式下读取 SD 卡热图；Bootloader 模式下挂载 `C-THERMAL` 升级盘 |
| **CDC ACM** | 免驱虚拟串口，实时镜像固件运行日志 |

### 固件协同

Studio 会按设备固件版本渐进启用能力，旧固件仍可正常使用其余功能。

| 固件版本 | 新增能力 | 在 Studio 中的体现 |
|---|---|---|
| v1.1 | `0x07` 原始温度命令与 PING 能力位 | 测温分析页 |
| v1.1.2 | PING 应答追加 patch 字段 | 显示完整三段版本号 |
| v1.1.3 | 拍照改为后台写卡 | 拍照结果等待与反馈 |
| v1.1.5 | 48 字节 `SETTINGS_GET` 与 param 12 | 缩放插值设置 |
| v1.1.6 | 拍照后通知主机介质变化 | 相册自动刷新 |

## 快速开始

### 环境要求

- Windows 10 1803 及以上（WinUSB 与 USB 复合设备支持）
- Go 1.27（`go.mod` 当前为 1.27.3）
- MyGo v0.10.0（通过 `go.mod` 的 `tool` 指令使用，无需单独安装）
- 无需 MinGW / GCC、Node.js 或 WebView
- MP4 录制需要系统 `PATH` 中存在带 `libx264` 的 `ffmpeg`，没有时自动回退 GIF

### 构建与运行

```powershell
# 以纯 Go 模式构建
$env:CGO_ENABLED='0'
go build .

# 开发模式
go tool mygo dev

# 打包 Windows 安装包，输出到 build/
go tool mygo build -platform windows/amd64
```

## 目录结构

```text
c-thermal-studio/
├─ main.go                 应用入口、窗口、菜单与退出清理
├─ mygo.json               MyGo 应用名称、标识与版本
├─ resources/              应用图标等打包资源
└─ internal/
   ├─ app/                 UI 与设备之间的应用层
   ├─ transport/           WinUSB 传输与 EP0 会话心跳
   ├─ protocol/            AA55 协议、参数、图像与温度解码
   ├─ thermal/             测温分析计算：调色板、统计、剖面、曲线
   ├─ uvc/                 Media Foundation 取流与 MP4 / GIF 录制
   ├─ gallery/             SD 卡扫描、BMP 解码与批量导出
   ├─ serial/              Win32 串口枚举与 CDC 匹配
   ├─ logview/             串口日志会话、过滤与导出
   ├─ uf2/                 UF2 校验与 .bin 转换
   ├─ flashjob/            后台固件升级作业
   ├─ prefs/               应用偏好持久化
   ├─ usbsniff/            USBPcap + tshark 协议抓包（开发者工具）
   └─ ui/
      ├─ common/           主题、图标与通用控件
      ├─ shell/            窗口外壳、侧边栏、托盘与状态栏
      └─ pages/            概览、屏幕、预览、分析、相册、日志、升级、设置
```

## 相关仓库

| 仓库 | 说明 |
|---|---|
| **C-thermal Studio** | 本仓库，热成像相机的 Windows 桌面配套应用 |
| **C-thermal** | 固件仓库，位于同级目录 `../c-thermal`，设备协议与硬件约束的真相源 |

更多规划与设计取舍见 [ROADMAP.md](ROADMAP.md)。
