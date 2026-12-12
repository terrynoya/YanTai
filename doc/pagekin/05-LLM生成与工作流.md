# 05 · LLM、生成所有权与工作流

源码：`electron/llm/`、`electron/controllers/generation-controller.ts`、`electron/services/main-generation-*.ts`、`src/services/workflows/`、`src/stores/workflow-store.ts`、`src/services/generation/`

---

## 1. 模型协议（主进程工厂）

`LLMFactory.getProvider(model)`：

| protocol | 实现 |
| --- | --- |
| `openai` | Chat Completions 兼容（DeepSeek、硅基、Ollama `/v1` 等） |
| `openai-responses` | OpenAI Responses |
| `gemini` | Gemini 原生 |
| `anthropic` | Messages（智谱 Anthropic 等） |

协议未知则回退 openai。另有：上下文窗口探测、流式 `visible-stream`、代理失败诊断、参数策略 `generation-parameter-policy`（推理强度 ≠ 创作策略）。

全局模型配置走 `llm-controller`：`list/save/delete/discover`、默认模型、**按阶段模型**（规划/写稿/审稿/修稿/定稿后处理）、嵌入与重排模型、测连通。Key 在应用数据目录，不进作品 SQLite 正文。

---

## 2. Generation Owner（防「生成与事实错位」）

`generation-controller` 按打开的 Database 建 `createMainGenerationOwner`：

- **执行租约** `ModelExecutionLeaseRegistry`：限制并发模型调用。
- **源绑定** `generation-source-binding`：提示词所依据的蓝图范围、知识快照、草稿身份；提交大纲/蓝图时 `assertSourcesCurrent`。
- **预算** `main-generation-plan`：超预算 `TaskBudgetPreflightError`，请求根本不发（渲染侧有对应文案）。
- 订阅当前 `WebContents` 收流；关库拆 owner。

生成种类通过 channel 类型并集挂上：架构、蓝图、目录、角色提案、图谱、导入、行内编辑、审修、定稿后处理、旧名单恢复等。不是「一个 chat completion 打天下」，而是 **每种任务有合同**。

`generation-ledger-admission`：打开项目时封未完成账本，半截输出不能冒充已提交事实。

---

## 3. 渲染进程 Workflow

`src/services/workflows/` 定义 **作者可见步骤**（写章、批量章、架构、目录、导入、审修恢复…）。`chapter-workflow.ts` 把蓝图桥字段、`threadTasks`（本章线索任务）、知识查询提示、字数目标打成 `ChapterInfo` 再交给生成。

`workflow-store.ts`（Zustand）：

- 进行中 / 历史 / 暂停 / 取消
- **资源声明冲突**（例如定稿后处理与正文共享写锁）
- **冻结当次 Skill 快照** `freezeWritingSkillsSnapshot`
- 失败：提示词超长、工作流取消、预算、本地化 `authorError`
- 完成事件 `WORKFLOW_COMPLETE` → toast，可跳转运行页

运行 UI：`src/components/stage/run/`、`src/components/run/`。产品上的「运行侧页」即此，不是通用聊天。

---

## 4. 提示词与材料

- `src/services/prompts/`、`builtin-prompt-templates.ts`、`prompt-catalog.ts`
- `chapter-materials.ts`、`chapter-context-readers.ts`：按章组装，不塞全书
- `src/shared/character-timeline-prompt.ts`：把连续性节点压成「作者设定自第 N 章起… / 定稿记录原文…」，每角色最多 8 条、内容截断
- `select-planning-materials`（服务测试可见）：规划材料选择

超长：压缩参考材料或拒绝发送；有的路径会根据服务商报错记下真实窗口再缩减重试（README）。

---

## 5. 对 NovelEditor

- **Owner + 源绑定 + ledger** 对应 Hertz 侧「一次 runId、上下文快照、确认写入才入账」。
- Workflow 资源锁对应：同一章不要同时扩写和确认。
- 阶段模型：技术文档 L4/分工模型可直接对这张表。
- 不要做隐藏的无限 chat；Pagekin 1.3 后聊天入口都藏了，主路径是按钮工作流。
