# lightfrp

轻量级 TCP 反向代理工具。服务端（frps）用 Go 编写，客户端（frpc）用 Zig 编写并编译为单一静态二进制，无运行时依赖。

适合需要将内网服务暴露到公网的场景：SSH、HTTP 服务、数据库调试端口等。

---

## 目录

- [架构设计](#架构设计)
- [快速上手](#快速上手)
- [配置参考](#配置参考)
- [构建说明](#构建说明)
- [协议说明](#协议说明)
- [当前能力](#当前能力)

---

## 架构设计

```
公网用户                frps（公网服务器）              frpc（内网机器）
    │                        │                               │
    │── TCP connect ────────▶│                               │
    │                        │◀─── 控制通道（长连接）────────│
    │                        │         Auth + Heartbeat      │
    │                        │                               │
    │                        │─── NewTunnel(id, port) ──────▶│
    │                        │                               │── connect local service
    │                        │◀─── 数据通道（新 TCP 连接）───│
    │◀─── 数据流 ────────────│──────────────────────────────▶│
```

**控制通道**：frpc 主动连接 frps，发送 Token 认证，之后维持心跳（30s/次）。frps 在 60s 内未收到心跳则断开连接。

**数据通道**：每当有公网用户连接到 frps 的映射端口，frps 向 frpc 发送 `NewTunnel` 消息，frpc 同时建立两条 TCP 连接（一条到 frps 数据端口、一条到本地服务），进行双向字节中继。

**设计原则**

| 决策 | 选择 | 原因 |
|------|------|------|
| 控制协议 | 自定义二进制帧 | 零依赖，适合 Zig，二进制体积小 |
| 数据通道 | 按需新建 TCP 连接 | 最简单，易调试；连接池留作 v2 |
| Zig 版本 | 0.14.x | 当前稳定版 |
| 仓库结构 | Monorepo | 协议变更时两端同步 |
| 并发模型 | Go goroutine-per-conn + Zig thread-per-tunnel | Zig async 在 0.14 尚不稳定 |

---

## 快速上手

### 前提

- 一台有公网 IP 的服务器（运行 frps）
- 内网机器（运行 frpc）

### 第一步：启动 frps（公网服务器）

**编辑配置文件 `frps.toml`：**

```toml
bind_addr = "0.0.0.0:7000"   # 控制端口，frpc 连接此处
data_port = 7001              # 数据端口，frpc 打开数据通道连接此处
token     = "your-secret"    # 认证 Token，两端必须一致
log_level = "info"            # debug | info | warn | error

[[tunnel]]
name        = "ssh"
remote_port = 6000            # 公网用户连接此端口即可访问内网 SSH
```

**启动：**

```bash
./frps -c frps.toml
```

```
level=INFO msg="starting frps" bind=0.0.0.0:7000 data_port=7001
level=INFO msg="listening for control connections"
```

### 第二步：启动 frpc（内网机器）

**编辑配置文件 `frpc.toml`：**

```toml
server_addr = "1.2.3.4:7000"  # 公网服务器地址
token       = "your-secret"   # 与 frps 一致
log_level   = "info"

[[tunnel]]
name        = "ssh"
local_addr  = "127.0.0.1:22"  # 内网本地服务地址
remote_port = 6000             # 对应 frps 中配置的 remote_port
```

**启动：**

```bash
./frpc frpc.toml
```

```
[INFO]  starting frpc, server=1.2.3.4:7000
[INFO]  connected to 1.2.3.4:7000
[INFO]  authenticated, data_port=7001
```

### 第三步：连接内网服务

```bash
ssh -p 6000 user@1.2.3.4
```

公网用户连接 `1.2.3.4:6000`，流量经过 frps → frpc 中继后到达 `127.0.0.1:22`。

---

### 多隧道示例

同时暴露 SSH 和 Web 服务：

**frps.toml：**

```toml
bind_addr = "0.0.0.0:7000"
data_port = 7001
token     = "your-secret"
log_level = "info"

[[tunnel]]
name        = "ssh"
remote_port = 6000

[[tunnel]]
name        = "web"
remote_port = 8080
```

**frpc.toml：**

```toml
server_addr = "1.2.3.4:7000"
token       = "your-secret"
log_level   = "info"

[[tunnel]]
name        = "ssh"
local_addr  = "127.0.0.1:22"
remote_port = 6000

[[tunnel]]
name        = "web"
local_addr  = "127.0.0.1:8080"
remote_port = 8080
```

---

## 配置参考

### frps.toml

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `bind_addr` | string | `"0.0.0.0:7000"` | 控制端口监听地址 |
| `data_port` | int | `7001` | 数据通道监听端口 |
| `token` | string | （必填）| 认证 Token |
| `log_level` | string | `"info"` | 日志级别：`debug` / `info` / `warn` / `error` |
| `[[tunnel]].name` | string | — | 隧道名称（仅用于日志） |
| `[[tunnel]].remote_port` | int | （必填）| 公网映射端口 |

### frpc.toml

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `server_addr` | string | （必填）| frps 地址，格式 `host:port` |
| `token` | string | （必填）| 认证 Token，与 frps 一致 |
| `log_level` | string | `"info"` | 日志级别 |
| `[reconnect].base_delay_s` | int | `5` | 首次重连等待秒数 |
| `[reconnect].max_delay_s` | int | `60` | 最大重连等待秒数（指数退避上限）|
| `[[tunnel]].name` | string | — | 隧道名称（仅用于日志） |
| `[[tunnel]].local_addr` | string | （必填）| 内网服务地址，格式 `host:port` |
| `[[tunnel]].remote_port` | int | （必填）| 对应 frps 的 `remote_port` |

---

## 构建说明

### 构建 frps（Go）

```bash
cd frps

# 本机构建
make build          # 输出 bin/frps

# 运行测试
make test

# 交叉编译发布版本（Linux amd64/arm64、macOS arm64）
make release
```

Go 1.24+ 和 Make 是唯一依赖。

### 构建 frpc（Zig）

需要 Zig 0.14.x（[下载地址](https://ziglang.org/download/)）。

```bash
cd frpc

# 本机构建（当前平台）
zig build               # 输出 zig-out/bin/frpc

# 运行单元测试
zig build test

# 交叉编译：Linux x86_64 musl 静态二进制（兼容 kernel 3.x+）
zig build -Dtarget=x86_64-linux-musl -Doptimize=ReleaseSafe

# 交叉编译：Linux arm64 musl
zig build -Dtarget=aarch64-linux-musl -Doptimize=ReleaseSafe

# 交叉编译：Windows x86_64
zig build -Dtarget=x86_64-windows-gnu -Doptimize=ReleaseSafe

# 交叉编译：macOS arm64
zig build -Dtarget=aarch64-macos -Doptimize=ReleaseSafe

# 一次性编译全部 5 个目标
zig build release
```

Linux musl 版本为**完全静态链接**，不依赖系统 libc，可在任意 Linux 发行版（kernel 3.x+）上直接运行，包括 Alpine、最小化 Docker 镜像等。

---

## 协议说明

lightfrp 使用自定义二进制帧协议，所有整数为大端序。

### 帧格式

```
┌─────────────────┬──────────┬─────────────────┬────────────────────┐
│   Magic  (4B)   │ Type (1B)│  Length  (4B)   │   Payload  (N B)   │
│  0x4C465250     │          │                 │                    │
└─────────────────┴──────────┴─────────────────┴────────────────────┘
```

Magic = `LFRP`（ASCII），用于拒绝误连接。

### 消息类型

| 类型 | 值 | 方向 | 说明 |
|------|----|------|------|
| Auth | `0x01` | C→S | 客户端发送 Token |
| AuthResp | `0x02` | S→C | 认证结果 + data_port |
| NewTunnel | `0x03` | S→C | 通知客户端建立数据通道 |
| Heartbeat | `0x04` | C↔S | 保活 ping |
| HeartbeatResp | `0x05` | S→C | 保活 pong |

完整规范见 [`protocol/spec.md`](protocol/spec.md)。

---

## 当前能力

### 已实现（MVP）

- **TCP 反向代理**：支持任意 TCP 协议（SSH、HTTP、数据库等）
- **Token 认证**：控制通道建立时验证，Token 错误立即断开，frpc 不重试直接退出
- **多隧道**：单个 frpc 可同时维护多条隧道
- **心跳保活**：30s 发送一次，60s 无响应自动重连
- **指数退避重连**：5s → 10s → 20s → 40s → 60s（上限可配置）
- **隧道错误隔离**：单条隧道中断不影响其他隧道和控制通道
- **跨平台**：frpc 支持 Linux（musl 静态，kernel 3.x+）、Windows、macOS，单命令交叉编译

### 测试覆盖

- 26 项单元测试（Go 17 + Zig 11），全部通过
- Go 集成测试：完整 auth → NewTunnel → bridge → echo 数据回路
- 5 个 E2E 场景验证：正常连接、数据流、心跳超时重连、错误 Token 拒绝、端口占用错误处理

### 计划中（v2）

- frpc 主动心跳超时检测（规范要求，当前依赖 read error 被动检测）
- 多客户端并发连接
- 数据通道连接池（减少首字节延迟）
- TLS 支持（接口已预留，不影响现有 proxy 层）

---

## 项目结构

```
lightfrp/
├── frps/                    # Go 服务端
│   ├── cmd/frps/main.go     # 入口：flag 解析 + 依赖注入
│   ├── internal/
│   │   ├── config/          # TOML 配置加载
│   │   ├── protocol/        # 帧编解码（纯函数，无 I/O）
│   │   ├── auth/            # Authenticator 接口 + Token 实现
│   │   ├── transport/       # Listener/Dialer 接口 + TCP 实现 + Bridge
│   │   ├── proxy/           # 控制会话 + 数据通道调度
│   │   └── log/             # slog 封装
│   ├── frps.toml            # 示例配置
│   └── Makefile
│
├── frpc/                    # Zig 客户端
│   ├── src/
│   │   ├── main.zig         # 入口
│   │   ├── config.zig       # 手写 TOML 解析器
│   │   ├── protocol.zig     # 帧编解码
│   │   ├── auth.zig         # Token 认证流程
│   │   ├── transport.zig    # TCP Conn 抽象
│   │   ├── control.zig      # 控制循环 + 心跳 + 重连
│   │   ├── tunnel.zig       # 隧道 Bridge 线程对
│   │   └── log.zig          # 级别日志
│   ├── frpc.toml            # 示例配置
│   └── build.zig            # 跨平台构建脚本
│
└── protocol/
    └── spec.md              # 协议规范
```
