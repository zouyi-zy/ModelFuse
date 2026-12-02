# ModelFuse

ModelFuse 是一个面向个人开发者的轻量级本地 Agent 模型路由、配额调度与预算控制桌面工具。

前端界面以零构建原生 HTML/CSS/JS 内嵌于单个 Go 可执行文件中，使用独立的配置目录（`~/.config/modelfuse`）、缓存目录和默认本地网关端口（`127.0.0.1:3435`），不会修改电脑上已有的其他 Agent 原始配置文件。

## 核心功能

- **Agent 模型与账号总览**：查看各本地 Agent 当前使用的模型、模型服务与账号 / Key，支持一键快速切换。
- **服务可用性与多 Key 池**：支持 OpenAI Chat / Responses、Anthropic、Gemini 等协议，支持目录探测、流式连通性测试、多 API Key 切换与实时余额查看。
- **临期订阅优先与自动故障切换**：
  - 优先消耗即将到期的订阅额度；
  - 订阅额度耗尽或请求失败时自动切换至其他可用订阅账号；
  - 仅在所有订阅账号均不可用时回退至按量 Provider；
  - 逐步解释每次请求的候选排序、失败原因与自动切换路径。
- **按量预算护栏**：支持设置每日按量费用上限与单个任务独立费用上限（签发短期任务 Key），预算达上限前在本地网关自动拦截并停止按量请求（HTTP 429）。
- **费用与流式性能监控**：按今日总费用、任务费用、账号/服务费用汇总账单，实时统计首字等待时间（TTFT）、输出速度（tok/s）与流式断流次数。

## 快速使用

### 方式一：直接下载运行（Windows，推荐）

前往本仓库 **Releases** 页面下载 `ModelFuse.exe`，直接双击即可打开桌面端控制台（Windows 10/11 自带 WebView2 运行时，无需安装 Node.js 或 Go）。

也可在终端以 Web 控制台模式运行：

```powershell
.\ModelFuse.exe web --addr 127.0.0.1:3540
```

### 方式二：从源码编译

环境要求：Go 1.25+（无需 Node.js / npm）。

```powershell
# 编译 Windows 桌面端（含内嵌前端与系统托盘）
go build -tags "production" -trimpath -ldflags="-s -w -H windowsgui" -o ModelFuse.exe .

# 编译纯命令行 / Web 版
go build -tags "nogui" -trimpath -ldflags="-s -w" -o ModelFuse-cli.exe .
```

## 测试

```powershell
go test ./internal/simplebudget ./internal/settings ./internal/gateway ./internal/gui -run "TestConsole|TestSimple|TestPayAsYouGo"
```
