# I008-R002 需求验收报告：详细内置技能与提示词解耦

**验收结论**　已完成。按用户要求于 2027-01-01 完成[本迭代](iteration.md)的交付验收，范围与外部验证限制见[封板记录](iteration.md#验收与封板)。

## 原始验证记录

以下保留当时的结果和未完成项。最终状态以上述结论为准。

**迭代：** [I008](iteration.md)
**需求：** [R002](R002-requirement.md)
**验收结论：** 代码验收通过，待用户确认

## 1. 需求级结论

R002 的代码范围已完成自动化验收：资源工具清单、内置标准包、只读安装与既有页面呈现均有对应验证。未连接真实模型、真实 Agent/MCP 远端或外部资源，因此不将其表述为现场诊断验收；最终封板仍需用户确认并与 R004 的按需激活集成共同验证。

## 2. 验收环境和范围

实施分支创建后记录实际提交、命令、测试和页面结果。I002–I007 的用户确认归档不替代 I008 的验证。

## 3. 任务验收汇总

| 任务 | 名称 | 结果 | 证据 |
|---|---|---|---|
| T01 | 资源工具与提示词清单 | 通过 | `docs/design/builtin-skill-capabilities.md`；工具目录漂移测试；Host/Docker Agent 监听工具 allowlist 回归测试。 |
| T02 | 标准内置包与模板 | 通过 | 27 个资源包加 application-diagnosis；嵌入包完整性、中文单文件结构及原生工具名称验证。 |
| T03 | 单一来源安装与只读呈现 | 通过 | API 启动安装路径；隔离 PostgreSQL 的幂等、变更版本、冲突、只读与复制测试；既有页面以 source= built-in 控制只读动作。 |

## 4. T01 任务验收

**验收目标：** 27 类型全部覆盖；实际工具名、参数、输出契约能定位源代码；无工具类型明确不可用而不是填通用口号。

**验证步骤与结果：**

- 核对 27 个规范资源类型、Direct 注册器、Agent allowlist、MCP 动态能力和无专用工具类型，形成 `docs/design/builtin-skill-capabilities.md`。
- 历史 `references/tools.md` 中可稳定表达的工具用途、对象定位、参数来源和结果范围已提炼回相应中文 `SKILL.md`；完整 Schema 仍由运行时 Tool Catalog 提供，不在技能中复制易过期的 JSON。
- `go test ./mcp -run TestAgentToolNamesMatchSupportedResourceToolkits -count=1` 覆盖 Host/Docker 监听工具的 Agent allowlist。

**遗留事项：** 无代码遗留；R004 负责把这批技能按需激活到诊断运行时。

## 5. T02 任务验收

**验收目标：** 解析器逐包验证；工具名/Schema 漂移测试；示例可由实际定义校验；扫描无凭据、无擅自写操作、无重复大段通用规则。

**验证步骤与结果：**

- `go test ./skill/builtin -run TestPackagesCoverApplicationAndEveryResourceKind -count=1` 验证 28 个嵌入包均由标准解析器解析、名称完整、只有 `SKILL.md`，且每份正文包含统一的六个质量章节。
- 包正文分别说明调查路径、对象范围、工具协同、分页/截断、只读边界和 Direct/Agent 差异；无原生工具类型明确记录能力缺口，不虚构工具。
- `go test ./...` 与 `go vet ./...` 通过；`git diff --check` 无空白错误。

**遗留事项：** 不执行包内脚本，也不将所有技能正文预先注入模型；该激活链路属于 R004。

## 6. T03 任务验收

**验收目标：** 重复启动不增版本、变更内容形成新版本、历史版本保留；接口及 UI 均不可修改内置对象，可复制为自有对象。

**验证步骤与结果：**

- API 在 `migrations.Apply` 成功后加载嵌入包并调用 `InstallBuiltins`；安装以平台 Scope advisory lock 串行化。
- 一次性 `pgvector/pgvector:pg16` 容器上执行 `OPSK_TEST_DATABASE_URL=… go test -tags integration ./skill -count=1`：首次安装、同摘要重复安装、内容变更新版本、同标识用户对象冲突、内置对象拒绝删除、复制为自有技能均通过。容器已停止并自动删除。
- 页面既有 `source !== 'built-in'` 的编辑动作保护与“内置 · 只读”标识未改动；`npm run check`（0 errors / 0 warnings）、`npm run test`（23 文件、116 测试）及 `npm run build` 均在本次不修改前端情况下通过。

**遗留事项：** API 实例必须先完成数据库迁移；worker 不独立执行安装，避免在无表数据库启动时产生隐式迁移职责。

**后续调整：** 上述为当时验收边界，现已被 I009 R012 统一角色入口替代。所有角色先在迁移锁下初始化；Server 与 Worker 共用内置技能安装逻辑，并由安装锁保证幂等。当前职责见[部署指南](../../../guides/deployment.md)。

## 需求级遗留事项与用户确认

自动化代码验收通过，等待用户确认。真实模型、外部数据库、MCP Server 与 Agent 的现场连通性未在本需求中执行；R004 完成技能激活后需在实际诊断流中复核。
