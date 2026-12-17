# ADR-0014：Connector 注册表按 Resource Kind 分派

- 状态：已接受
- 日期：2026-12-17
- 替代：ADR-0010 第 2 条

## 背景

Resource Catalog 按 `kind + schema_version` 校验资源配置。Connector Registry 另外维护同一个 schema 版本号的上下界和重叠区间。目前所有默认 Connector 对每个 kind 都只有一个工厂，区间排序和重叠校验没有选择多个实现。

## 决策

1. Registry 将每个 Resource Kind 唯一映射到一个 Adapter Factory。
2. Resource Catalog 负责配置 Schema 的版本校验；Adapter 负责该 kind 当前支持的连接和工具语义。
3. 未知 Kind 返回 unsupported。若未来同一 Kind 存在真实、不可共用的连接协议实现，再引入显式分派条件并以契约测试覆盖。

## 后果

- 移除没有对应实现的版本范围、排序及重叠区间逻辑。
- Schema 版本升级不再要求机械增加一条 Connector 注册；Resource Schema 与 Connector 的维护边界清晰。
