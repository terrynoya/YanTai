# 03 · SQLite、迁移与仓储

源码：`electron/database.ts`、`electron/migrations/`、`electron/repositories/`

---

## 1. 打开作品库

`createProjectDatabase`：以 `wx` 创建空文件（权限 0600）→ `foreign_keys=ON` → `initializeLegacyBaselineSchema` → `migrateSchema` 到当前桌面版本。

`initProjectDatabase`：

1. `openCanonicalProjectData` 核对项目目录与探测时的库/WAL 身份；
2. `journal_mode=WAL`、`foreign_keys=ON`；
3. `fenceProjectSession`；
4. `admitGenerationLedger`（生成账本封口，防半截生成当事实）。

全局同时只挂一个 `projectDb`。路径解析在 `project-data-locator.ts`（规范目录名常量 `CANONICAL_PROJECT_DIRECTORY`）。

---

## 2. Schema 版本

`CURRENT_DESKTOP_SCHEMA_VERSION = 13`（`desktop-registry.ts`）。

迁移不是「一把 ALTER」：registry 在 **内存库** 上逐步 apply，用 `sqliteSchemaFingerprint` 验证每步指纹，再对真实库跑同一套。这是为了旧项目、donor 列差异（如 characters.avatar）仍能对上。

| 编号 | 文件 | 大意 |
| --- | --- | --- |
| 0/1 | `m00` + baseline | 核心表：项目、章、草稿、角色、蓝图基线 |
| 2 | m01 | `generation_runs` 生成运行 |
| 3 | m02 | 角色身份稳定化 |
| 4–7 | m03/m06 | 审稿周期、合并快照 |
| 5 | m04 | 导入效果账本 |
| 6 | m05 | 角色资产（头像等） |
| 8 | m07 | 章节回收站 |
| 9 | m08 | **连续性基础**：`character_continuity_events`、线索指派、蓝图建议、豁免 |
| 10 | m09 | 批注历史 |
| 11 | m10 | AI 源绑定 |
| 12 | m11 | 审稿证明 v2 |
| 13 | m12 | 蓝图桥字段 |

README 写明：高版本打开过的作品 **旧版打不开**。这是指纹迁移 + 单向升级的产品代价。

---

## 3. 连续性表（m08，对 NovelEditor 最有价值）

`character_continuity_events`：

- 按角色 `subject_id` + `aspect`（位置/实力/身心/物品/近况/**relation**）+ `effective_chapter`
- `provenance_json.kind ∈ author | derived | adopted | legacy`
- **APPEND-ONLY**：`BEFORE UPDATE` 触发器 `RAISE ABORT`
- relation 行必须有 `target_id`

另有：

- `consistency_exemptions`：蓝图「有意安排」豁免（全书或按章）；NULL 章号用部分唯一索引
- `blueprint_continuity_suggestions`：定稿后对后续蓝图的补丁建议（pending/accepted/rejected/stale）
- `narrative_thread_assignments`：线索在某章 advance/resolve

---

## 4. Repository 分工

仓储类基本是 **静态方法 + `getProjectDb()`**，SQL 写在仓库、契约类型在 `src/shared`。

| 仓库 | 职责 |
| --- | --- |
| `project-core-repository` | 作品核心、大纲提交收据 |
| `blueprint-repository` | 章节蓝图范围提交 |
| `draft-repository` | 草稿身份、版本、状态 |
| `content-repository` | 正文 |
| `character-repository` / `character-roster-repository` | 名单事实 |
| `character-continuity-repository` | 时间线事件读写 |
| `narrative-thread-repository` | 线索计划/事件/指派 |
| `review-cycle-repository` / `revision-repository` | 审稿-修稿环 |
| `finalization-repository` | 定稿与 outbox |
| `generation-run-repository` + `generation-ledger-admission` | 生成运行与封账 |
| `chapter-deletion-repository` | 回收站 |
| `replacement-impact-repository` | 重开定稿影响 |
| `import-*-repository` | 导入批次与效果 |
| `recovery-candidate-repository` | 失败恢复卡片 |
| `plot-tree-repository` | 剧情树派生（只读展示） |
| `llm-repository` | 项目侧模型记录（全局配置另存） |

草稿有 `draft-source-guard`：源草稿变更后禁止沿用旧生成。

---

## 5. 对 NovelEditor（SQLite→MySQL）

- **学：** 版本化 SQL 迁移 + 校验；连续性事件追加不改写；定稿/生成分开表。
- **慎抄：** SQLite 触发器、部分索引、`json_extract` CHECK。MySQL 要用应用层或生成列代替。
- **主键：** Pagekin 混用 INTEGER 自增与 TEXT id；NovelEditor 技术文档已定 UUID，迁移更简单。
- **单连接作品库：** Hertz 多请求并发时要用连接池 + 作品级锁，不能照搬「全局一个 Database」。
