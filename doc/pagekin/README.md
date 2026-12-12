# Pagekin 源码分析索引

本地对照源码：`C:\Work\GitHub\Pagekin`（`package.json` 版本 **1.5.5**，GPL-3.0）。本目录文档是 NovelEditor 侧的阅读笔记，**不是** Pagekin 官方文档，也不可当 GPL 代码移植说明书。

| 文档 | 内容 |
| --- | --- |
| [Pagekin产品深度分析.md](Pagekin产品深度分析.md) | 产品定位、与墨灵/NovelEditor 对照（先读这份） |
| [01-源码总览.md](01-源码总览.md) | 进程、目录、数据流、领域原则 |
| [02-主进程IPC与安全.md](02-主进程IPC与安全.md) | Electron 主进程、IPC `handle()`、会话租约、MCP |
| [03-SQLite迁移与仓储.md](03-SQLite迁移与仓储.md) | 项目库、schema 13、Repository |
| [04-知识库LanceDB.md](04-知识库LanceDB.md) | 切片、嵌入、全文回退、重排、防剧透 |
| [05-LLM生成与工作流.md](05-LLM生成与工作流.md) | 三协议、Generation Owner、渲染进程 Workflow |
| [06-一致性时间线线索定稿.md](06-一致性时间线线索定稿.md) | 连续性事件、线索、定稿外向箱、蓝图检查 |
| [07-渲染进程界面状态.md](07-渲染进程界面状态.md) | 流程脊 UI、Zustand、CodeMirror、关系图 |
| [08-导入备份Skill发布.md](08-导入备份Skill发布.md) | 导入、便携包、WebDAV、Skill、发版 |
| [09-对NovelEditor借鉴.md](09-对NovelEditor借鉴.md) | 可学契约 vs 不要抄的形态 |

官方用户说明与 ADR 仍以 Pagekin 仓库 `docs/` 为准。
