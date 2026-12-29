# I0014-R002 渠道模型列表滚动验收记录

## T01 布局与回归

修复前，1440px 窗口的编辑删除按钮超出列表 3px，450px 窗口下预览列表超宽 162px。

在 `frontend` 执行 `node_modules/.bin/playwright test -g 'fits the engine bar|empty channel list' --workers=2 --timeout=20000`，3 项通过。模拟接口覆盖 320、390、450、768、1280、1440px 下单模型预览与编辑，无横向溢出和列表纵向滚动。1440px 下新增第二个模型可完整显示。24 个模型时桌面和窄屏均可纵向滚到最后一项，桌面新增后焦点进入新模型名称。窄屏保留渠道表单自身的纵向滚动。

`npm run check` 零错误、零警告，`npm test` 377 项通过，`npm run build` 通过。待用户验收。
