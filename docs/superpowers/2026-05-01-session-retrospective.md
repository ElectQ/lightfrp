# lightfrp MVP Session 复盘

Date: 2026-05-01  
Workflow: Superpowers (brainstorming → writing-plans → using-git-worktrees → subagent-driven-development → finishing-a-development-branch)

---

## 一、完整工作流程

```
brainstorming
  └─ 设计问答（5 轮单选）→ 规格文档
       └─ writing-plans
            └─ frps 实现计划 + frpc 实现计划（各 10 个 Task）
                 └─ using-git-worktrees（.worktrees/feat/impl）
                      └─ subagent-driven-development（Task × 18）
                           ├─ implementer → spec-reviewer → code-quality-reviewer
                           └─ finishing-a-development-branch（merge + cleanup）
                                └─ 自测报告 + README
```

---

## 二、设计阶段收敛的 5 个关键决策

| 决策 | 选择 | Rationale |
|------|------|-----------|
| 控制协议 | 自定义二进制帧 | 零依赖，适合 Zig，体积小 |
| 数据通道 | 按需新建 TCP 连接 | 最简单，易调试；连接池留 v2 |
| Zig 版本 | 0.14.x | 当前稳定版，避免迁移成本 |
| 仓库结构 | Monorepo | 协议变更时两端同步 |
| 并发模型 | goroutine-per-conn + thread-per-tunnel | Zig async 在 0.14 不稳定 |

---

## 三、计划与实际执行的关键偏差

### 3.1 规格审查阶段触发的补丁

原始计划 frps proxy 层未明确处理 PendingMap 超时后的清理。spec-reviewer 做了"规格意图推断"而非字面对照：

- **原计划**：`handleUserConn` 超时后直接关闭连接
- **补丁**：新增 `PendingMap.Delete(id)` + 在超时和写失败路径调用它

### 3.2 代码质量审查触发的架构调整（超出"质量"范畴）

| 问题 | 严重程度 | 根因 |
|------|----------|------|
| `ControlSession.Run()` 缺 `context.Context` 参数 | 高 | 计划未设计 context 传播链 |
| heartbeat deadline 只在 HeartbeatMsg 时续期 | 中 | 计划伪代码精度不足 |
| `dataLn` goroutine 无关闭信号 | 中 | 计划忽略了数据监听器的生命周期 |

这三处触发了真实的代码重构，不只是表面修缮。

### 3.3 E2E 测试暴露的运行时 Bug（计划完全未覆盖）

**① frpc 双关闭 panic（Zig 值语义陷阱）**

`Conn` 按值复制后，两个 copyLoop 线程共享同一底层 fd，两次 `close()` 触发 `EBADF → unreachable`。

- 修复：`copyLoop` 改用 `dst.closeWrite()`（`posix.shutdown(.send)`），完整 close 推迟到两线程 join 后
- 连锁副作用：`net.Pipe` 不支持 `CloseWrite`，测试回归 → 引入 `halfClose()` 兼容补丁

**② frps Bridge 提前析构**

原 `Bridge()` 等第一个方向完成即通过 defer 关闭两端，echo 回程数据被截断。

- 修复：等两个方向都完成 + `halfClose()` 实现单向 FIN 语义，让对端收到 EOF 再关闭读端

### 3.4 Final Code Review 的 frpc 系统级修复

| Bug | 修复方式 |
|-----|---------|
| **g_cancel 别名**：重连时重置为 false，旧 session 的 tunnel 线程仍持有指针，变成操作"别人的" cancel flag | 每次 reconnect 从堆上分配新 cancel flag，故意不释放（leak 换安全，每次重连泄漏 1 字节可忽略） |
| **心跳线程 join 阻塞 30s**：整睡 30s 导致断线后等半分钟才能重连 | 改为 250ms 轮询 cancel flag |
| **BridgeArgs 堆泄漏**：`Thread.spawn` 失败路径未 destroy | 两个错误路径都加 `alloc.destroy(fwd/rev)` |
| **handleDataConn 无 deadline**：慢/恶意连接可永久占用 goroutine | 读 4 字节 tunnel_id 前设 5s deadline，成功后清除 |

---

## 四、最终测试结果

| 项目 | 结果 |
|------|------|
| Go 单元测试 | 17/17 通过 |
| Zig 单元测试 | 11/11 通过 |
| E2E 场景（5 个） | 5/5 通过 |
| 跨平台编译（4 个目标） | 4/4 通过 |
| Linux 3.x io_uring 安全性 | ✅ 确认为 rodata 字符串常量，非可调用函数 |

---

## 五、Superpowers 工作流优点

**1. 设计与实现强制分离**  
brainstorming 通过一问一答收敛关键决策，每项有明确 rationale。如果直接写代码，这些决策会隐式嵌入，变成事后难以更改的假设。

**2. 两阶段审查有效分离关注点**  
spec-reviewer 只查"做没做"，code-quality-reviewer 只查"做好没好"。两者分开避免了审查者在"功能完整性"和"代码健壮性"之间摇摆。实际效果：PendingMap 清理遗漏被 spec-reviewer 抓住，context 传播缺失被 code-quality-reviewer 抓住，两类问题未混淆。

**3. subagent 上下文隔离**  
每个 Task 启动全新 subagent，无历史决策的"记忆包袱"，防止错误认知传播。

**4. 问题在 commit 前被发现**  
18 个 Task 中，被两阶段审查在 commit 前阻止的问题有 7 个，避免了这些缺陷进入集成测试才发现的高调试成本。

---

## 六、Superpowers 工作流缺点

**1. 无法覆盖"只有运行才能发现的 bug"**  
Zig 值语义双关闭 panic 和 Bridge 提前析构都是静态分析无法发现的问题，只有 E2E 联调才能触发。**工作流缺少强制冒烟运行门控**——应在 final code review 前插入一次真实 e2e。

**2. 计划伪代码精度创造隐藏模糊空间**  
时序敏感逻辑（`SetDeadline` 在 switch 外还是 switch 内）在伪代码层面不可见。这类逻辑需要序列图或显式不变量说明，而不只是伪代码。

**3. 跨 Task 系统级不变量存在盲区**  
g_cancel 别名 bug 是 `control.zig` + `tunnel.zig` 两个 Task 交叉产生的系统级问题，per-Task reviewer 没有完整的跨模块系统视角，只能靠 final review 发现。

**4. 并发专项审查能力不足**  
通用 code-quality-reviewer prompt 对 Zig 并发安全（值类型 fd 共享、cancel flag 生命周期）的判断力不足。并发密集模块需要专用 reviewer prompt 描述具体并发不变量。

**5. 流程开销与任务规模不成比例**  
`log.zig`（40 行，1 个逻辑点）走三个 subagent 的成本超过任务本身。简单叶节点模块应允许跳过 code-quality-reviewer。

---

## 七、建议改进

| 场景 | 改进措施 |
|------|---------|
| 含运行时并发行为的模块 | final code review 前插入强制 E2E 冒烟测试 |
| 并发密集模块（Zig / Rust / C） | 编写专用并发安全 reviewer prompt，列出模块级并发不变量 |
| 时序 / 顺序敏感逻辑 | 计划中用序列图代替伪代码 |
| 叶节点简单模块（< 100 行，1 个职责） | 跳过 code-quality-reviewer，仅做 spec review |
| 跨模块系统不变量 | 在计划文件中单独列"系统级约束"小节，final reviewer 重点核查 |
