# I0014-R003 模型选择弹窗等宽验收

**验收结论**　已完成。按用户要求于 2027-01-01 完成[本迭代](iteration.md)的交付验收，范围与外部验证限制见[封板记录](iteration.md#验收与封板)。

## 原始验证记录

以下保留当时的结果和未完成项。最终状态以上述结论为准。

T01 在诊断新建会话、巡检新增任务中打开分组菜单。Playwright 用例 `shows provider type icons in diagnosis and inspection model selectors` 在 1440、390、1280px 三种窗口宽度下核对弹窗和完整选择框的实际宽度，误差均小于 1px。切换渠道、选择同名模型及图标回显通过。使用模拟接口，待用户验收。
