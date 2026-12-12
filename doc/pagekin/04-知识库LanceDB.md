# 04 · 知识库与向量检索

源码：`electron/knowledge-base.ts`、`vector-store.ts`、`embedding.ts`、`rerank.ts`、`lance-database.ts`、`controllers/kb-controller.ts`

---

## 1. 语料种类

`KnowledgeCorpusKind`：

- `reference`：导入的参考小说/资料（仿写约束，不与正文混）
- `project-knowledge`：定稿后处理写入的本书正文切片
- `unknown`：旧数据

块记录含可选 `chapterNumber` / `chapterTitle`，供 **按章过滤**（补写中间章不召回本章及之后定稿）。

---

## 2. 存储

- 向量：LanceDB（`@lancedb/lancedb`），Arrow schema（id、docId、text、vector 定长 float32 列表等）。
- 无向量或检索模型不可用：`src/shared/full-text-search.ts` 中文拆词 + 排序。
- 旧 `vectors.json` 若仍在项目目录 → **阻断迁移** `LEGACY_VECTOR_MIGRATION_BLOCKED`，避免静默损坏。

`embeddingSpaceFor(protocol, model)` 用 `protocol|baseUrl|modelName` 做指纹 + `l2` 距离。换嵌入模型必须重建空间（`planEmbeddingRebuild` / `activatePlannedEmbeddingSpace`）。

知识库写入有 `knowledge-source-gate`：与生成共用门闩，避免边写边检索不一致。

---

## 3. 检索流水线（`knowledge-base.ts`）

典型路径：

1. 确认项目路径与 gate；
2. `storeSearch` 向量召回（可先多召回）；
3. 可选 `rankPassages` 重排（失败则原序）；
4. 写作场景取 `WRITING_KNOWLEDGE_COUNT`；重排候选 `RERANK_CANDIDATE_COUNT`（`src/shared/knowledge-ranking.ts`）；
5. 返回带失败码的结果，嵌入 HTTP 失败会映射 `EMBEDDING_CONNECTION_FAILED` / 代理不可达。

生成时快照类型 `GenerationKnowledgeSnapshot`，把当次命中冻结进生成源绑定，避免「生成到一半知识库变了还当同一上下文」。

---

## 4. 与写作的衔接

- **定稿后处理**把确认正文切块入 `project-knowledge`（`finalization-*` / `generation-knowledge-source.ts`）。
- **导入参考小说**入 `reference`。
- 渲染进程 `src/services/knowledge-service.ts` 只做 IPC，不碰 Lance。

无嵌入配置时 UI 仍可全文检索；「检索模型」可单独配，缺省时用支持向量的默认对话模型顶替（产品 README）。

---

## 5. 对 NovelEditor

P0 可先 SQL 关键词 + 章号过滤；P1 再 embedding。接口应对齐：

```
Retrieve(workID, query, { maxChapter, excludeChapterAndAfter, topK, rerank })
```

换嵌入模型必须 **空间指纹 + 全量重建**，不要混维度。草稿不得入向量库。Pagekin 用 Lance + 本机文件；NovelEditor 网页侧可用 SQLite BLOB / 后期 Qdrant，但 **过滤规则与 gate** 应同等严格。
