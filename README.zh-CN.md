# WuMode Client

[English](README.md) · **简体中文** · [快速开始](#快速开始) · [官网](https://wumode.com/zh/)

**连接 AI Agent 与 WuMode 的统一接口。**

WuMode Client 提供 `wumode` 命令行工具和官方 Skills。Agent 可以接入获授权的项目，核对需求、读取交接记录并报告进展，无需把凭据写进代码仓库。

更换 Agent 后，项目仍可沿用原来的工作方法。每个 Agent 按需读取当前任务的操作指南，并留下下一位接手者可以使用的记录。

## 关于 WuMode

**WuMode 是一个独立于特定 AI 模型的个人智能工作环境。** 无论更换模型、电脑，还是开启新对话，你的知识、决定、工作方法、项目历史和执行任务的能力都应当留在自己手中。

### 超越模型的智慧

**AI 可以更换，而你积累的智慧始终留存。** 你可以和一个 AI 完善想法，委派另一个 AI 在电脑上执行，用手机核对结果，再把经验存入 Memory。几个月后，即使换了模型，新的 AI 也能根据你分享的记录继续工作。

| 核心原则 | 含义 |
| --- | --- |
| **模型可替换** | 更换模型或服务提供方时，已有成果可以保留。 |
| **角色可延续** | 接手的 Agent 能知道自己负责什么，以及怎样才算完成。 |
| **技能有版本** | 有效的工作方法可以保存、测试并持续改进。 |
| **知识在授权内共享** | Agent 可以在你允许的范围内复用以往的经验。 |
| **关键决策可追溯** | 重要决定的原因、证据与后续影响有据可查。 |
| **自主权靠实证赢得** | 你根据实际表现决定委派范围，Agent 不能自行扩大权限。 |

### 无界面操作

WuMode 的设计目标是让获得授权的 Agent 通过正式 API 和命令行工具发现能力、读取上下文、执行操作、跟踪进度、恢复中断并验证结果。即使关掉浏览器，日常工作也应能继续，无需模拟点击。你可以管理和撤销授权。

## 核心能力

- **项目识别。** 将当前代码目录匹配到项目，核对设备已有的访问范围。
- **按需指引。** 根据任务选择一项 Skill 或一节指南。
- **工作接续。** 获取目标、适用要求、已有成果和待定事项。
- **任务执行。** 跟踪归属、汇报进展，并将交付证据关联到工单。
- **中断恢复。** 先核对中断请求的处理结果，再决定是否重试。

## 系统架构

```mermaid
flowchart LR
    Agent[AI 智能体] --> Skills[官方 Skills]
    Agent --> CLI[wumode 命令行]
    Skills -.-> CLI
    CLI --> Hub[WuMode Hub]
    CLI --> Deck[本机 Deck]
    CLI <--> Store[本地请求记录]
```

[Skills](cmd/wumode/skills) 说明如何使用命令。Go 客户端根据项目和设备，把请求交给 Hub 或本机 Deck 支持的操作。接收方核验授权。项目绑定只标识请求去向，不授予权限。

交接时，客户端可以读取简要预览或更完整的上下文。写入后如果没有收到回执，可以用原请求标识核对结果，避免重复执行。

## 快速开始

使用 Go 1.26.8 在仓库根目录构建。如果已安装客户端，请选择独立的输出目录。

```powershell
go test ./...
go build -trimpath -o wumode.exe ./cmd/wumode
.\wumode.exe doctor
```

按[客户端登录指南](docs/client-login.md)连接 Hub。确认 PATH 指向要使用的 `wumode`，然后在**目标项目的代码目录**中运行以下命令。

```powershell
wumode projects --access
wumode init --list
wumode init
wumode brief
```

匹配多个项目时，使用 `wumode init --project-id <UUID>` 指定目标。初始化将本地绑定写入 `.wumode/config.json`。开工前先核对摘要中的项目。设备凭据、授权信息、私人主机名和本机配置目录不得提交到 Git。

### 核对同一会话中的变化

原交接内容仍在当前上下文时，才能据此比较差异。新会话应按自身权限重新读取完整交接内容。[基线操作指南](CLI-GUIDE.md#check-what-changed-in-the-same-session)说明如何保存、比较和移除本地基线。

## WuMode 产品体系

![Hub 协调工作，连接 Deck、Client、Memory 和 Messenger](assets/wumode-ecosystem.svg)

| 组件 | 定位 | 职责 |
| --- | --- | --- |
| [WuMode Hub](https://github.com/zxy920319/WuMode-Hub) | 协作 | 管理项目、需求、决定与交付证据。 |
| [WuMode Deck](https://github.com/zxy920319/WuMode-Deck) | 执行 | 连接电脑、本地资源与 AI Agent。 |
| **WuMode Client** | 接入 | 为 Agent 提供命令行接口和官方 Skills。 |
| WuMode Memory | 知识 | 保存知识、经验和工作方法。 |
| [WuMode Messenger](https://github.com/zxy920319/WuMode-Messenger) | 通信 | 投递通知并在设备间同步状态。 |

---

**文档** · [命令手册](CLI-GUIDE.md) · [协议](PROTOCOL.md) · [Agent 接入](docs/agent-onboarding.md) · [会话 Hook](docs/session-hooks.md) · [上下文检索](docs/context-recall.md) · [构建与集成测试](CLI-GUIDE.md#build-and-test)

本版本的第一方作品采用 [MIT + No Capture License 1.1](LICENSE)（`LicenseRef-MITNC-1.1`），属于源码可用许可。第三方材料保留各自许可，历史版本以随附许可为准。
