# Agent 工具面技术设计

| 项目 | 说明 |
| --- | --- |
| 文档类型 | 技术设计（能力总线 / Catalog / 与 LLM tool 协议） |
| 对照 | [Agent工具面与能力总线设计](Agent工具面与能力总线设计.md)、[Agent执行器设计](Agent执行器设计.md)、[技术设计文档](技术设计文档.md) §3.4 / §6 |
| 日期 | 2026-12-13 |
| 版本 | v0.1 |
| 状态 | 指导实现；本轮落地 `agenttool` 登记表 + `setup` 域 |

---

## 1. 目标与非目标

**目标**

- Agent 编排只依赖 **Catalog → LLM tools[] → Exec**，新增业务能力以 `Register` 完成。  
- HTTP Handler 与 Agent 工具共享校验与持久化（定调：`UpdateWork` 字段规则 ↔ `upsert_work_setup`）。  
- 意图过滤读取能力上的 `IntentTags`，避免每个意图手写工具名 map 散落。

**非目标（本阶段）**

- 标准 MCP JSON-RPC 对外服务。  
- 动态加载 `.so` / 远程 tool server。  
- 前端注册工具。

---

## 2. 包结构

```
server/internal/agenttool/
  types.go       # Def, Risk, Result, Context 接口
  registry.go    # Register / Specs / Exec / ForIntent

server/internal/handler/
  agent_registry.go   # 组装默认 Registry（绑到 API / agentRunCtx）
  agent_setup.go      # setup 域执行（或内联）
  agent_tools.go      # 存量工具实现；逐步迁入 Register
  agent.go            # RunThread：Specs/ForIntent/Exec 走 Registry
  work.go             # WordsPerChapter / DefaultDraftMaxChars / UpdateWork
```

原则：`agenttool` **不** import `handler`（避免环依赖）；`Context` 用接口或由 handler 传入闭包。

---

## 3. 核心类型

```go
package agenttool

type Risk string

const (
  RiskRead   Risk = "read"
  RiskMutate Risk = "mutate"
  RiskDraft  Risk = "draft"
)

// Def 一条能力；Register 后进入 Catalog。
type Def struct {
  Name        string
  Description string
  Parameters  map[string]any // JSON Schema object properties
  Required    []string
  Domain      string
  Risk        Risk
  // IntentTags: 非空时，对应粗意图目录会带上本工具；
  // 空标签的工具仅出现在 general（完整目录）或显式 all。
  // 另：Domain 级约定 — "setup" 意图自动包含 Domain=="setup" 的工具。
  IntentTags []string
  Run        func(ctx Ctx, args map[string]any) Result
}

type Result struct {
  OK      bool
  Summary string
  Content string
  Data    map[string]any
  Mutated bool
  DraftID string
  DraftTxt string
}

// Ctx 由 handler 实现：WorkID、DB、Stream、LLM、当前章等。
type Ctx interface {
  WorkID() string
  // 具体执行器可 type-assert 到 *handler.agentRunCtx 的适配器
}
```

`Registry`：

| 方法 | 行为 |
| --- | --- |
| `Register(Def)` | 同名覆盖或 panic（开发期建议 panic 防漏） |
| `Specs() []llm.Tool` | 全量 Catalog → OpenAI 风格 tools |
| `ForIntent(intent string) []llm.Tool` | 裁剪后 Catalog |
| `Exec(name, ctx, argsJSON) Result` | 查表执行；未知名返回失败 Result |

LLM 层继续用现有 `llm.Tool` / tool_calls，**不改** Provider 协议。

---

## 4. 与 RunThread 的衔接

```
detectIntent(instruction)
tools := registry.ForIntent(intent)  // 取代手写 filterToolsForIntent map
loop:
  model(tools) → tool_calls
  for call := range calls:
    out := registry.Exec(call.Name, rc, call.Args)
    emit SSE tool event
    append tool result message
```

存量 `agentToolSpecs` + `execTool` switch：**本轮**改为「Registry 优先；未注册名再 fallback」或一次性迁完。推荐一次性迁完，避免双轨。

---

## 5. 意图与目录策略

| intent | 目录规则 |
| --- | --- |
| `create_character` | Domain `cast` 的 read+mutate；排除 draft |
| `setup` | Domain `setup` 全部 + 只读 list_chapters（可选） |
| `draft` | body draft + 只读 list + upsert_outline + analyze |
| `analyze` | risk=read 为主 |
| `general` | 全量 Specs() |

关键词（定调）：`定调`、`作品设定`、`目标字数`、`每章字数`、`文风`、`叙事风格`、`计划章数` 等 → `setup`。与「加角色」冲突时：**更具体的动词优先**（「给定调加一句文风」→ setup；「加角色」→ cast）。

---

## 6. 定调工具契约

### 6.1 `get_work_setup`

**参数：** 无  

**返回 Content（JSON）：**

```json
{
  "title": "...",
  "genre": "...",
  "audience": "",
  "language": "zh",
  "pov": "第三人称限制",
  "chapterCount": 30,
  "targetWords": 150000,
  "wordsPerChapterOverride": 0,
  "wordsPerChapterLocked": false,
  "wordsPerChapter": 5000,
  "styleGuide": "...",
  "themeOneLiner": "",
  "draftMaxCharsDefault": 5000,
  "note": ""
}
```

`wordsPerChapter` / `draftMaxCharsDefault` 用现有 `WordsPerChapter` / `DefaultDraftMaxChars`。未定调时 `wordsPerChapter=0`，`draftMaxCharsDefault=1800`，`note` 说明之。

### 6.2 `upsert_work_setup`

**参数（皆可选，缺省表示不改）：**  
`genre`, `audience`, `language`, `pov`, `chapterCount`, `targetWords`, `wordsPerChapterOverride`, `wordsPerChapterLocked`, `styleGuide`, `themeOneLiner`, `title`

**行为：** 与 `PUT /api/v1/works/:id` 同一套校验与赋值；`Save` 后返回与 get 相同形状 JSON。  

**禁止：** Agent 默认不传 `force` 类绕过；无此参数。

---

## 7. HTTP 与工具共用

抽出（可在 `handler` 内）：

```go
func applyWorkSetup(w *model.Work, patch workSetupPatch) error
func workSetupView(w model.Work) map[string]any
```

`UpdateWork` 与 `upsert_work_setup` 均调用之，避免字段漂移。

---

## 8. 前端

- `AgentPane`：工具成功且 `mutated` 时已有 `work.load` 则足够刷新定调页；确认 setup 工具也置 `Mutated=true`。  
- 占位符增加定调例句。  
- 无需为每工具改 UI。

---

## 9. 测试

| 用例 | 期望 |
| --- | --- |
| Registry 注册重复名 | 测试期失败 |
| ForIntent(`setup`) | 含 get/upsert_work_setup，不含 draft_chapter_body |
| WordsPerChapter 派生 | 与 work_setup_test 一致 |
| upsert 只改 genre | 其它字段保留 |
| 未知工具名 Exec | OK=false |

---

## 10. 迁移清单（存量工具）

将下列 `Register` 迁入同一 Registry（本轮或紧随）：

- list/create/update_character  
- list/create_chapter  
- upsert_outline  
- draft_chapter_body  
- analyze  
- **get/upsert_work_setup（本轮必加）**

每条补齐 `Domain` / `Risk` / `IntentTags`。

---

## 11. 安全

- Catalog 仅进程内白名单；不接受请求体「附加 tools」。  
- Exec 前校验 `work_id` 与租约（沿用 RunThread 已持有的 `rc`）。  
- Description 可提示模型，**不能**作为授权依据。

---

## 12. 修订记录

| 版本 | 日期 | 说明 |
| --- | --- | --- |
| v0.1 | 2026-12-13 | 初稿：agenttool 包、Registry、意图目录、定调 API 契约、与 HTTP 共用 |
