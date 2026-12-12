# 02 · 主进程、IPC 与安全边界

源码：`C:\Work\GitHub\Pagekin\electron\`

---

## 1. 启动链（`main.ts`）

1. Windows 关 GPU sandbox、设 `AppUserModelId`。
2. `userData`：`--user-data-dir` 或 `app-data-locator` 默认目录（`ai-novel-writer`）。
3. **单实例锁**（发版冒烟可绕过）。
4. 全局数据迁移 `runGlobalDataMigration`（旧 `~/.vela` → 新目录）。
5. 网络代理 `applySavedNetworkProxy`。
6. 创建 `BrowserWindow`；导航被限制（官网首页用独立 handler）。
7. `registerIPCHandlers()` + `registerMCPHandlers()`。
8. 更新：Windows 可下载安装；macOS 只提醒并打开 GitHub Release。
9. 可选 **release vector / homepage smoke**（打包后资格检查，90s 超时）。

关闭窗口走 `window-controller` 的 exit guard，渲染进程可拦截「未保存」。

---

## 2. IPC 纪律

**唯一合法注册入口：** `electron/ipc/handle.ts` 的 `handle(channel, fn)`。

- 包装 `ipcMain.handle`：捕获异常 → `publicIpcError`（仅已登记文案）。
- 返回 `{ success: false }` 时剥离未登记 `errorCode`。
- `guardIpcRegistration` 拦截未走 `handle()` 的注册；打包后 `rejectUnlistedIpc`。

`preload.ts` 只暴露：

```ts
window.aiNovelAPI = { invoke, on, once, send, setZoomLevel, setZoomFactor, getZoomLevel }
```

类型在 `src/shared/desktop-api.ts`。渲染侧 `src/services/ipc-client.ts` 封装 invoke。

通道命名：`域:动作`，例如 `project:open`、`llm:save-model`、`finalization:commit`、`skills:install-local`。

---

## 3. Controller 注册顺序（`ipc-handlers.ts`）

窗口 / 通知 / 官网 / 模型资源页 → 配置 / 应用数据 / 写作统计 → **项目**（含云绑定清理）→ 归档 / WebDAV → 文件系统 / 外置文件授权 → **生成（依赖 LLM controller）** → 数据库查询 → 头像 → **定稿 / 章节生命周期** → 知识库 → 导入。

生成控制器最重：按 **打开的 Database 实例** 挂 `MainGenerationOwner`，订阅 `WebContents` 推流。关库时 `onProjectDatabaseBeforeClose` 必须同步，禁止 async listener。

---

## 4. 项目会话租约（`project-access.ts`）

打开项目后上下文大致为：

- `projectId`（manifest `project.json`）
- `rootPath`
- `leaseId`（UUID）
- 数据库身份（防探测后文件被换）

写 IPC 普遍 `assertCurrentProjectContext(context, getCurrentProjectPath())`。过期/根路径不符/库文件不符抛 `ProjectSessionStaleError`。这是防止「A 窗口关掉后 B 窗口打开另一部书，A 的回调仍写入」的核心。

存储路径有 **preflight**（盘符、权限、规范路径），避免把库放到不支持的位置。

---

## 5. 文件系统与授权

`fs-controller`：读写作目录内相对路径；外置文件必须先走 `external-file-grant`（用户选文件发 grant）。导入小说、头像、Skill 本地包都走对话框授权，而不是渲染进程任意路径。

Skill 装包（`writing-skill-package.ts`）：拒绝符号链接、限制深度/体积、只读文本扩展名、禁止 NUL 字节。对齐「Skill 不能在用户电脑执行代码」。

---

## 6. MCP（存在但不是写作主路径）

`electron/mcp/mcp-manager.ts`：stdio/SSE 拉起 MCP server，工具/资源描述进 IPC。配置在全局数据目录。产品 README 强调桌面写作不依赖聊天 Agent；MCP 是侧能力，**NovelEditor 不必为对标而先做 MCP**。

---

## 7. 对 NovelEditor（Hertz）的映射

| Pagekin | NovelEditor 建议 |
| --- | --- |
| `handle()` + 失败码白名单 | HTTP 中间件统一 `error.code`，禁止把 SQL/堆栈给前端 |
| `ProjectSessionContext` | 打开 Work 发 lease；写 API 带头 |
| preload 窄桥 | 浏览器无此层；鉴权 token 替代 |
| 外置文件 grant | 上传接口 + 服务端落 `blobs/`，不信客户端绝对路径 |
