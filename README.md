# C-thermal Studio

[C-thermal](https://github.com/penC-QuQ/c-thermal) 热成像相机的 Windows 桌面配套小工具，用纯 Go + [MyGo](https://github.com/egoist/mygo) 写成。

> **说明**：这个项目基本是**随便用 AI 跑出来的**，主要是给手头的相机配个能用的电脑端。代码和架构都没怎么讲究，以“能跑就行”为主，随缘维护，遇到奇怪的 bug 很正常。

## 功能

- 屏幕镜像、虚拟按键、参数配置
- UVC 实时热成像预览与测温分析（支持录制）
- SD 卡相册浏览导出、串口日志查看
- 一键 UF2 固件升级

## 构建与运行

环境要求：**Windows 10+**、**Go 1.27+**（无需 CGO、Node.js 或 WebView；录制 MP4 需要系统 `PATH` 中有 `ffmpeg`，没有则自动回退 GIF）。

```powershell
# 直接构建
$env:CGO_ENABLED='0'
go build .

# 开发模式
go tool mygo dev

# 打包 Windows 应用（输出到 build/）
go tool mygo build -platform windows/amd64
```

## 相关仓库

- 固件与硬件：[penC-QuQ/c-thermal](https://github.com/penC-QuQ/c-thermal)
