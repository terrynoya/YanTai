# 08 · 导入、备份、Skill、发布

---

## 1. 导入小说

`electron/controllers/import-controller.ts` + `src/services/workflows/import-workflow.ts` + `import-run-orchestrator.ts`。

- 对话框多选 txt/md/epub（epub：`epub-extraction-service.ts`）
- 用途：参考小说 vs 我的原稿（定稿导入）
- 可选反推设定/架构/角色/蓝图：只补空白，冲突进建议
- 可中断；`继续导入` 不重做已提交批次（`import-run-repository`、m04 效果账本）
- 导入源身份有 secret，避免把路径/指纹乱写进可分享包

渲染：`ImportNovelDialog.tsx`。

---

## 2. 项目格式与便携包

规范目录 + `project.json` manifest（`src/shared/project-format.ts`）。

- 导出/恢复：`portable-project-archive.ts`、worker 线程打 zip，恢复 **永远是新副本**
- 旧项目：`legacy-project-copy-import`（ADR-0020），转换不调用 AI
- 知识库可随包带 portable snapshot（无向量则目标机重建）

---

## 3. 备份

- 本机打包
- **WebDAV**：`webdav-backup-service.ts` + `cloud-backup-controller`（connect / bind / backup / list / restore-copy / cancel）
- 凭据 `cloud-credential-store`，项目绑定 `cloud-project-binding-store`
- 删除项目时清云绑定

---

## 4. Skill

渲染：`src/services/agent/skill-registry.ts`、`writing-skill-bindings.ts`（阶段绑定 + 运行时冻结）。

主进程：`app-data-controller` 通道 `skills:list-user | inspect-github | install-github | pick-local | install-local | uninstall-user`。

`electron/services/writing-skill-package.ts`：检查 SKILL.md、捆绑 references 文本、体积/深度/扩展名限制、sha256。内置技能 `src/shared/builtin-writing-skills.ts`。

工具注册表 `tool-registry.ts` 存在，但产品主路径是 **提示词 Skill**，不是开放 Agent 循环执行任意工具。

---

## 5. 配置、统计、更新

- 全局提示词模板：`prompt:load-global/save/delete`
- 写作统计 ledger：`writing-stats-controller`
- 更新：`update-controller` + GitHub Release；Windows electron-updater；macOS 打开浏览器
- 安装包未签名 / macOS ad-hoc：README 对用户说明

发版脚本：`scripts/release-win-verify.mjs`、mac 制品、vector smoke。品牌仍用内部 id `ai-novel-writer`，产品名 Pagekin。

---

## 6. 插件

`plugins/dsh-ai-novel-writer`：DeepSeek Harness Web 插件，MIT，冻结，能力远小于桌面，**不读** 桌面 SQLite。分析桌面写作时可以忽略。

---

## 7. 对 NovelEditor

导入要有 **批次账本 + 可恢复中断**；备份与作品库分离；Skill 预览再装、运行冻结 checksum。网页侧用对象存储替代 WebDAV 即可，契约（只附加、不覆盖作者事实）保持不变。
