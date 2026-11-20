# C-thermal Studio

C-thermal 热成像相机（AT32F435 + MLX90640）的 Windows 桌面配套应用。使用纯 Go + MyGo Native UI 开发，零 CGO、零 WebView，提供 UVC 实时热成像预览、设备状态、屏幕镜像、参数配置、SD 卡相册、串口日志与 UF2 固件升级等功能。

关联固件仓库：`../c-thermal`。设备 USB 标识为 `VID 0xFFE7 / PID 0x0721`，包含 WinUSB、UVC、USB 大容量存储与 CDC ACM 四条通道。

## 功能状态

| 功能 | 状态 | 说明 |
|---|---|---|
| 设备连接与状态 | 已完成 | WinUSB 枚举、`AA55` 协议、EP0 会话心跳、热插拔重连，识别 App 在线与 Bootloader 模式 |
| 设备屏幕镜像 | 已完成 | 320×240 RGB565 截屏流、按需/定时刷新、PNG 保存与剪贴板复制 |
| 虚拟遥控器 | 已完成 | 左/右/确认/电源拍照按键模拟，支持界面按钮与快捷键 |
| 参数配置 | 已完成 | 叠加层、伪彩、刷新率、发射率、背光、语言，RTC 同步与恢复出厂（二次确认） |
| SD 卡相册 | 已完成 | 自动定位可移动磁盘、扫描 `IMG_*.bmp`、缩略图浏览、最近邻放大导出 PNG、删除 |
| 串口日志 | 已完成 | 按 VID/PID 自动匹配 CDC 串口，实时滚动、过滤、暂停、清空与导出 |
| 固件升级 | 已完成 | 升级页、`.bin` → `.uf2` 转换、后台升级作业、自动进 Bootloader 与进度日志均已验证；已用 `thermal_camera.uf2` 完成真机刷写并恢复 App |
| UVC 实时预览 | 已完成 | 纯 Go Media Foundation 枚举 C-thermal 摄像头，读取 32×24 YUY2 原始帧并实时渲染，支持像素风/平滑缩放与单帧抓取 |
| 原始温度矩阵与高级测温 | 计划中 | Phase 4 方向，需固件扩展协议（原始温度数组、区域统计、温度曲线等） |

## 环境要求

- Windows 10 1803 及以上（WinUSB 与 USB 复合设备支持）
- Go 1.27（`go.mod` 当前为 1.27.3）
- MyGo v0.10.0（通过 `go.mod` 的 `tool` 指令使用，无需单独安装）
- 保持 `CGO_ENABLED=0`，无需 MinGW/GCC、Node.js 或 WebView

## 常用命令

```powershell
# 构建
$env:CGO_ENABLED='0'; go build .

# 静态检查与测试
$env:CGO_ENABLED='0'; go build ./...
go vet ./...
go test ./...

# MyGo 检查与开发运行
go tool mygo vet
go tool mygo dev

# 发布打包（输出到 build/，含 Windows 安装包）
go tool mygo build -platform windows/amd64
```

### 自动化 UI 冒烟

e2e 构建会链接 MyGo automation 插件，仅用于本地测试，发布包不包含该插件。

```powershell
$env:CGO_ENABLED='0'
go build -tags e2e -o bin\cthermal-studio-e2e.exe .

$env:MYGO_AUTOMATION="$env:TEMP\cthermal-studio.sock"
.\bin\cthermal-studio-e2e.exe

mygo-automation open --socket $env:MYGO_AUTOMATION --session smoke
mygo-automation snapshot -i --session smoke
mygo-automation press key=gallery --settle --session smoke
mygo-automation wait key=gallery-refresh --session smoke
mygo-automation menu 文件 退出 --session smoke
```

## 目录结构

- `main.go`：应用入口、窗口、菜单与退出清理
- `mygo.json`：应用名称、标识、版本与打包输出配置
- `automation_e2e.go`：`e2e` 构建标签下的 automation 插件注册
- `internal/app/`：应用层，连接状态机、屏幕抓取循环、参数缓存与各类动作
- `internal/transport/`：WinUSB 底层传输与 EP0 会话心跳
- `internal/protocol/`：`AA55` 协议编解码、设备客户端、参数与 RGB565 图像解码
- `internal/uf2/`：`.bin` → `.uf2` 转换、`C-THERMAL` 卷查找与升级流程
- `internal/flashjob/`：后台 UF2 升级作业与进度日志
- `internal/gallery/`：SD 卡扫描、BMP 解码、放大导出与删除
- `internal/serial/`：Win32 串口枚举、CDC VCP 匹配、读写与 DTR 控制
- `internal/logview/`：串口日志会话、环形缓冲、暂停/过滤/导出
- `internal/usbsniff/`：USBPcap + tshark 抓包与协议解码（开发者工具）
- `internal/uvc/`：纯 Go Media Foundation 取流、YUY2/NV12/RGB32 解码与 UVC 摄像头枚举
- `internal/ui/common/`：主题、图标与通用控件
- `internal/ui/shell/`：窗口外壳、侧边栏、状态栏与通知条
- `internal/ui/pages/`：按页面拆分的 Native UI 视图

## 真机测试注意事项

- 默认 `go test ./...` 会跳过需要设备的用例；联机测试使用 `$env:CTHERMAL_LIVE_TEST='1'; go test ./...`。
- UVC 取流测试：`$env:CTHERMAL_UVC_TEST='1'; go test -run TestLive -v ./internal/uvc`。
- UF2 真机刷写测试：`$env:CTHERMAL_FLASH_TEST='...\thermal_camera.uf2'; go test -run TestLivePrepareFlashAndUpgrade -v ./internal/app`。该用例会真实刷写设备，仅在明确需要时执行。
- WinUSB 与 CDC 串口同一时间只能由一个进程占用。联机前关闭 `cthermal.py`、串口助手及其他 Studio 实例。
- 打开串口日志会置位 DTR（固件据此点亮 USB 图标），不会主动复位设备；停止监视后应立即释放串口。
- 正常退出应用会发送 `SESSION_OP_DETACH` 并关闭句柄。退出后应确认设备 USB 图标熄灭，且没有残留的 `0x86` 管道占用。
- 固件写入与进入 Bootloader 属于破坏性操作：仅在明确需要时执行，升级期间保持 USB 连接，不要拔线、断电或强制结束进程。
- 相册页的删除与导出会直接操作 SD 卡文件，操作前确认选中项。设置页的「应用」「恢复出厂设置」「同步电脑时间」会写入设备参数，冒烟测试时保持只读。
