# I008-R009 技能行展开与版本发布追溯验收

**验收结论**　已完成。按用户要求于 2027-01-01 完成[本迭代](iteration.md)的交付验收，范围与外部验证限制见[封板记录](iteration.md#验收与封板)。

原失败清单中的 `TestSkillPackageLifecycle`、`TestInstallBuiltinsIsIdempotentAndProtectsUserSkills`、`TestCapabilityVersionLifecycle`、`TestInspectionDeletePreservesRuns` 和 `TestConcurrentSchedulersAndWorkers` 在隔离 PostgreSQL 16 上全部复测通过。

## 原始验证记录

以下保留当时的结果和未完成项。最终状态以上述结论为准。

**状态：** 本需求实现与针对性验证完成，待用户验收；全量数据库集成套件存在已确认的基线失败。

## 已实现

- 技能详情在对应表格行下展开，保留顶部统计卡和列表工具栏。
- 横向时间轴无外框、无独立背景；选中、悬停与按下均不铺背景。圆点在轴上，版本状态、发布时间、发布者及说明在下方居中展示。
- 版本详情始终展开，保留来源版本、全部属性与导出；适用对象、标签、许可等均读取选中版本，长描述与允许工具单行省略并有完整 Tooltip。
- 包目录与阅读/源码区域继承展开行背景；图片等比预览，二进制文件展示路径、大小与 SHA-256。Markdown 不执行原始 HTML、不加载远端图片。
- 发布最终确认填写说明；发布失败不关闭编辑弹窗、不丢失编辑内容，新增与编辑重试均复用已创建的草稿。保留二进制附件字节。
- 后端从会话取得发布者，发布事务保存 ID 与姓名快照；用户改名或删除后仍保留当时姓名，导出包内容不变。数据库仍直接修改初始 SQL，不自动迁移已有部署。
- 清理旧详情选项卡、版本列表和文件列表的无引用 CSS；修复技能 CSS 中无效的 Svelte `:global()` 选择器，颜色使用现有主题令牌。

## 检查记录

- `frontend: npm run check`：0 错误、0 警告。
- `frontend: npm test`：27 个测试文件、140 项测试通过，包含样式契约、安全 Markdown 与页面测试。
- `frontend: npm run build`：通过。
- `frontend: npx playwright test e2e/skill-registry.spec.ts e2e/skill-workspace.spec.ts e2e/skill-row-detail-integrated-preview.spec.ts --workers=2`：9 项通过，覆盖浅深色、窄屏、版本快照与滚动、阅读/源码、图片/二进制、只读权限、发布最终确认、失败重试、附件保留与共享弹窗布局。
- `backend: go test ./...`：通过。
- `backend: go test -tags integration ./skill -run TestSkillPublisherSnapshot -v`：使用本机 PostgreSQL 的独立临时 schema，通过初始化、发布失败回滚、发布者持久化、用户改名/删除后的姓名保留、范围默认引用、技能导出内容一致性验证；不修改部署业务 schema。
- `git diff --check`：通过。

## 已存在的数据库集成失败

执行 `go test -tags integration ./skill ./migrations` 有以下 5 项失败。另将当前 `HEAD` 的后端源码解包到临时目录、连接同一测试 PostgreSQL 并在独立 schema 重跑，确认基线同样失败，非本次引入。此次未扩展修改其业务逻辑或弱化断言。

| 测试 | 原始失败摘要 |
|---|---|
| `TestSkillPackageLifecycle` | 重名导入返回 `a skill with this name already exists`，旧断言期望冲突错误类型。 |
| `TestInstallBuiltinsIsIdempotentAndProtectsUserSkills` | 分层内置安装返回 `skill references invalid or unavailable data`。 |
| `TestCapabilityVersionLifecycle` | 旧生命周期用例编辑发布版本，返回 `only draft skill versions may be edited`。 |
| `TestInspectionDeletePreservesRuns` | `inspection conflict`。 |
| `TestConcurrentSchedulersAndWorkers` | `inspection conflict`。 |

## 未执行

未部署或更新运行中的应用，未执行旧库迁移，未提交或推送。浏览器使用真实页面组件与模拟 API；持久化通过上述真实 PostgreSQL 隔离测试核验，未以模拟接口结果代替数据库验证。最终视觉效果仍待用户现场验收。
