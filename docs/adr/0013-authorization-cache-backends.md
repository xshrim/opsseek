# ADR-0013：授权缓存后端

- 状态：已接受
- 日期：2026-12-17
- 替代：ADR-0007 的缓存后端实现选择；保留 PostgreSQL revision 失效契约

## 背景

授权 Scope filter 是可重建的派生数据。缓存后端支持 Memory、PostgreSQL 和 Redis，通过 `OPSK_CACHE_BACKEND` 选择，默认 PostgreSQL。revision 由 PostgreSQL 提供权威失效版本，所有后端的键都包含 revision，授权变化后不会命中旧结果。

## 决策

1. `OPSK_CACHE_BACKEND` 支持 `memory`、`postgres` 和 `redis`，默认 `postgres`。
2. 每次解析都从 PostgreSQL 读取 `authorization_revision`，并把它放入缓存键。任何相关变更递增 revision 后，旧值立即不可达。
3. 缓存读写失败时回源 PostgreSQL 重新计算权限，缓存永不作为授权事实来源。
4. Memory 使用最多 4096 项的 LRU；PostgreSQL 使用带 TTL 的 `cache_entries`；Redis 使用原生过期时间。
5. revision 只因授权相关事实变化而递增。用户/组状态、Scope 状态或父级、成员、角色、权限、角色绑定和资源角色绑定仍参与失效；资源元数据、模型连接测试及目录版本不触发全局失效。

## 后果

- PostgreSQL 是默认共享缓存；多副本可共享授权 Scope filter。Redis 可按部署需要启用，Memory 适用于单实例或无共享缓存环境。
- 多副本之间通过 PostgreSQL revision 保持及时撤权，revision 是共享失效点。
- Memory 有界；PostgreSQL 和 Redis 通过 10 分钟 TTL 淘汰过期缓存项。
