# AGENTS.md

本仓库为 **C-thermal** 热成像相机的 PC 端桌面配套应用（**C-thermal Studio**），使用 **纯 Go + MyGo Native UI**（`github.com/egoist/mygo`、`github.com/egoist/mygo/ui`）开发，零 CGO、零 WebView，提供实时画面预览、设备控制、参数配置、SD 卡相册管理、虚拟串口日志与 UF2 固件升级等功能。当前已落地纯 Go 设备底座、MyGo Native UI 主界面（概览、设备屏幕、设置、相册、日志、固件升级）以及基于 Media Foundation 的 UVC 实时热成像预览。

关联固件仓库位于同级目录 `../c-thermal`。

## 编码原则

- **最小改动**：只碰与当前任务相关的代码，不为将来需求提前抽象、不顺手重构无关文件。
- **简单优先**：能直白写就不包一层；重复两三处好过猜错的抽象（Karpathy：宁可复制粘贴，不要过早抽象）。
- **先读后写**：改文件前先读懂它怎么被用；不熟悉的代码当作用户的工作，查清再动。
- **不删除、Git 只读**：不删文件、代码、注释；可执行只读 git 命令读取信息（如 `git status`、`git diff`、`git log`、`git show`），禁止执行任何会修改工作区、暂存区或提交历史的 git 操作（如 `add`、`commit`、`checkout`、`restore`、`reset`、`clean`、`rm`、`push` 等）；需要清理的改动先说清理由，交给用户决定。
- **小步可验证**：一次只做一件事，每步都能构建通过（见「构建与测试」）；失败不要静默吞掉。

## 关联固件与协议真相源

设备通信协议与硬件约束一律以固件仓库 `../c-thermal` 为准，修改或扩展协议时不要在上位机侧臆测字段；固件的编码原则与构建烧录约定见 `../c-thermal/AGENTS.md`。

- **协议实现**：`../c-thermal/src/usb_protocol.h`、`../c-thermal/src/usb_protocol.c`
- **工具、联调与踩坑记录**：`../c-thermal/tools/AGENTS.md`
- **Bootloader 与 UF2 规格**：`../c-thermal/bootloader/README.md`

## 目录结构速览

- `AGENTS.md`：本协作与工程规范
- `ROADMAP.md`：目标定位、技术路线与分阶段计划
- `mygo.json`：MyGo 应用描述（名称、标识、版本、打包输出）
- `go.mod`、`go.sum`：Go 模块定义（标准库 + `golang.org/x/sys` + MyGo 及其传递依赖）
- `main.go`：应用入口、窗口创建、菜单与退出清理
- `resources/`：应用图标等打包资源
- `internal/`：核心复用库（纯 Go，`CGO_ENABLED=0`）
  - `internal/app/`：UI 与设备之间的应用层，负责连接状态机、屏幕抓取循环、参数缓存、截图/剪贴板/重启等动作
  - `internal/transport/`：纯 Go WinUSB 底层传输与 EP0 `0x18` 会话心跳
  - `internal/protocol/`：`AA55` 协议编解码、设备客户端、参数与 RGB565→RGBA/PNG 图像解码
  - `internal/uf2/`：`.bin` 转 `.uf2`（含向量表校验）、`C-THERMAL` 卷查找与一键 UF2 升级流程
  - `internal/flashjob/`：后台 UF2 升级作业与进度日志
  - `internal/gallery/`：SD 卡热图扫描、32×24 BMP 解码、最近邻放大导出与删除
  - `internal/serial/`：纯 Go Win32 串口枚举、CDC VCP 自动匹配、串口读写/DTR 复位与日志监听
  - `internal/logview/`：CDC 串口日志会话、环形缓冲、暂停/过滤/导出
  - `internal/uvc/`：纯 Go Windows Media Foundation 取流、YUY2/NV12/RGB32 解码与 UVC 摄像头枚举
  - `internal/usbsniff/`：USBPcap + tshark 抓包控制、静默 UAC 提权、`AA55`/MSC 事务解码与报告渲染
  - `internal/ui/common/`：主题、图标与通用卡片/状态控件
  - `internal/ui/shell/`：窗口外壳、侧边栏导航、状态栏与通知条
  - `internal/ui/pages/`：按页面拆分的 Native UI 视图（dashboard/screen/camera/gallery/logs/firmware/settings）
- `bin/`：历史构建产物目录（已写入 `.gitignore`）
- `build/`：MyGo 桌面打包输出（已写入 `.gitignore`）

## 代码风格

- **格式与工具**：纯 Go 工程，不引入 Node.js / WebView / 前端构建链；统一 `gofmt`，使用 Go 标准模块（`go.mod`）。
- **命名约定**：
  - Go 代码遵循标准惯例：导出标识符 `PascalCase`、包内私有 `camelCase`、包名简短小写无下划线。
  - 与固件协议或 Win32/WinUSB API 对应的常量、结构体字段保持清晰可对照的命名，避免生造同义词。
- **注释与日志**：
  - **尽量基本不写注释**：新代码默认不写注释，不写模板化大段块注释，也不逐行解释“这段在做什么”。只允许两类：导出函数或关键内部函数顶端一行简短中文注释说明作用；USB 协议时序约束、Win32/WinUSB 非常规行为、绕开某个 bug 这类必须交代“为什么”的一句 `//` 注释。已有注释保持不动（见「不删除」原则）。
  - 后端日志统一使用 Go 标准库 `log/slog`，日志信息使用中文，结构化输出关键字段（如端点、错误码、命令字）。
- **纯 Go 与并发约定**：
  - **保持 `CGO_ENABLED=0`**：与 MyGo 的零 CGO 设计保持一致。Windows 下直接通过 `golang.org/x/sys/windows` 调用 `setupapi.dll`、`winusb.dll`、`kernel32.dll`，不引入需要 MinGW/GCC 的 CGO 依赖。
  - **严格管理句柄与 goroutine 生命周期**：WinUSB 连接、EP0 心跳协程、设备轮询、串口读取一律由 `context.Context` 控制退出；应用关闭或主动断开时必须发送 `SESSION_OP_DETACH` 并关闭句柄，确保设备状态栏 USB 图标正常熄灭。
  - **控制管道串行化**：`EP 0x05` / `0x85` / `0x86` 的请求-应答事务必须加互斥锁串行执行，避免截屏与参数查询并发交错；EP0 控制传输与 bulk 通道互不阻塞但仍需防关闭竞态。
  - **错误显式向上传递**：USB 超时、设备拔出、校验失败必须返回明确错误并反馈到界面状态，不得静默吞掉。

## 构建与测试

- **写完自测**：完成代码编写或修改后，必须自行编译、静态检查并运行测试；涉及真机通信的改动，需在连接 C-thermal 设备后进行实际联机验证（若当前无真机连接，需在回复中明确说明未验证项）。
- **常用命令**：
  - Go 检查与测试：`CGO_ENABLED=0 go build ./...`、`go vet ./...`、`go test ./...`
  - 真机联机测试：`$env:CTHERMAL_LIVE_TEST='1'; go test ./...`（默认跳过需要设备的用例）
  - MyGo 构建值检查：`go tool mygo vet`
- **验证标准**：
  - `go vet ./...` 零告警、`go test ./...` 全部通过、`CGO_ENABLED=0 go build ./...` 成功。
  - 联机验证需确认：设备识别与热插拔重连正常、退出应用后设备 USB 图标熄灭、无 `0x86` 管道残留卡死。

### Native UI 自动化调试（MyGo automation）

修改或联调 Native UI 时，优先用 MyGo 的 automation 插件从外部驱动运行中的应用，而不是临时加截图钩子、强杀进程或依赖人工点击。它可以读取窗口元素树、按 `Key` 定位控件、点击/输入/截图，并用 `--settle` 等待界面稳定。

- **安装客户端**（在仓库根目录执行，构建的版本与 `go.mod` 中的 MyGo 一致）：
  ```powershell
  go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation
  ```
  若 `%GOPATH%\bin` 不在 `PATH`，使用 `$(go env GOPATH)\bin\mygo-automation.exe`。
- **构建 e2e 应用**（automation 只链接进 e2e 构建，发布包不包含）：
  ```powershell
  $env:CGO_ENABLED='0'
  go build -tags e2e -o bin\cthermal-studio-e2e.exe .
  ```
  插件注册文件为根目录 `automation_e2e.go`（`//go:build e2e`）。
- **启动并连接**（socket 放在用户临时目录；每个 agent/测试使用独立 `--session`，避免 ref 相互污染）：
  ```powershell
  $env:MYGO_AUTOMATION="$env:TEMP\cthermal-studio.sock"
  .\bin\cthermal-studio-e2e.exe
  mygo-automation open --socket $env:MYGO_AUTOMATION --session smoke
  mygo-automation snapshot -i --session smoke
  ```
- **常用操作**：
  ```powershell
  mygo-automation press key=settings --session smoke
  mygo-automation wait key=settings-apply --session smoke
  mygo-automation press key=screen-live --session smoke
  mygo-automation screenshot "$env:TEMP\screen.png" --session smoke
  mygo-automation menu 文件 退出 --session smoke
  ```
  首次使用先运行 `mygo-automation skills`，查看当前版本的完整命令、选择器、`--settle` 与 diff 语义。
- **测试纪律**：
  - 点击优先用 `key=<Key>`（页面/控件已设置 `Key`），不要依赖会随帧变化的 ref。
  - 页面切换后先 `wait key=...` 等待目标控件出现，不要靠固定 sleep。
  - 结束用菜单「文件 → 退出」或正常关窗，确保发送 `SESSION_OP_DETACH` 并释放 WinUSB/串口；不要在屏幕抓取途中强杀进程，否则设备可能残留「截屏忙」状态，需要重新插拔。
  - 自动化测试默认只读：未经明确要求，不点「恢复出厂设置」「开始升级」「删除」，不写固件、不删除 SD 卡文件。
  - `bin\cthermal-studio-e2e.exe` 仅用于本地调试，不要作为发布产物分发。
