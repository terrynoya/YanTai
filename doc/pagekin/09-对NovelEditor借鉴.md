# 09 · 对 NovelEditor 的借鉴与刻意不抄

源码阅读结论汇总。产品对照仍见 [Pagekin产品深度分析.md](Pagekin产品深度分析.md)；实现对照见 [技术设计文档](../技术设计文档.md)、[产品设计文档](../产品设计文档.md) §6.8。

---

## 1. 建议直接学的契约（与框架无关）

1. **作品会话租约**：打开作品发 lease；所有写请求校验；过期丢弃回调。
2. **失败码白名单**：用户只看见登记过的句子。
3. **作者事实 / 派生投影 / 建议队列** 三分，禁止模型静默改 L0。
4. **连续性事件追加写** + 按章投影读；提示词写明来源（作者 / 定稿原文）。
5. **线索到期任务**进当次写章材料，审稿核对，回收需确认。
6. **生成源绑定 + ledger 封账**：当次知识快照、蓝图范围、草稿身份变化则停止。
7. **确认稿 outbox**：正文先落盘，后处理失败可重试。
8. **重开定稿影响清单**，后续结构建议与正文解耦。
9. **RAG 章号过滤** + 嵌入空间指纹重建。
10. **Skill 只提示词**、安装预览、运行冻结。
11. **导入批次可续跑**，反推只补空白。

这些都可以在 Hertz + SQLite/GORM 里实现，不必 Electron。

---

## 2. 学交互、不要当中枢的部分

| Pagekin | NovelEditor |
| --- | --- |
| 流程脊四阶段 | 可作「新书向导」，工作台仍是左中右画布 |
| 运行侧页 | 映射为右侧思考区 + 任务列表，不要做成唯一 Agent 入口就消失 |
| Canvas 关系图 | 只读投影可做；**框选引用**必须在 Vue Flow 主画布 |
| CodeMirror 稿纸 | 正文页保留；中栏默认画布 |
| 批量连写 10 章 | 可后置；PRD 强调分章确认 |

---

## 3. 不要照搬的工程包袱

- GPL-3.0：**不要复制源码**；本文只描述行为。
- 全局单 `projectDb`：Web 多用户必须按作品连接/锁。
- SQLite 触发器与指纹迁移的复杂度：可用 golang-migrate 线性版本，但要有「打开过新库旧客户端拒绝」的产品说明。
- Electron 更新/签名/safe-file-system：网页部署用不上。
- MCP、冻结的 Harness 插件：非长篇一致性核心。
- 未签名安装包：与网页产品无关。

---

## 4. 建议的阅读顺序（继续下钻源码时）

1. `docs/product-domain.md`（官方）
2. `electron/database.ts` + `migrations/m08-continuity-foundation.ts`
3. `src/shared/character-timeline-prompt.ts` + `character-continuity.ts`
4. `electron/ipc/handle.ts` + `project-access.ts`
5. `generation-controller.ts` 前半（Owner）
6. `knowledge-base.ts` 检索与 chapter 过滤
7. `src/components/stage/StageShell.tsx` + `StageSpine.tsx`
8. `chapter-workflow.ts` 的 `ChapterInfo`

到此即可在 NovelEditor 里落地 P0/P1 一致性，而无需实现 Pagekin 全量桌面壳。
