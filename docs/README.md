# 文档索引

本目录存放版本发布说明与文档入口。项目主文档为根目录 [README.md](../README.md)。

## 核心文档

| 文档 | 内容 |
| --- | --- |
| [README.md](../README.md) | 简介、特性、架构、目录、从零到可用、开发模式、账户与权限、管理后台、数据模型与同步协议、部署、导出导入、版本、许可证、AI 协作开发 |
| [api.md](api.md) | 完整 HTTP API：初始化、账户、会话、同步、管理后台、错误码、分页 |
| [release-notes-v0.1.0.md](release-notes-v0.1.0.md) | v0.1.0 发布说明：亮点、验证结果、已知限制与复核点 |
| [CHANGELOG.md](../CHANGELOG.md) | 版本变更记录 |
| [VERSION](../VERSION) | 当前版本号（纯文本） |
| [LICENSE](../LICENSE) | GNU General Public License v3.0 全文 |

## 按主题查找

| 主题 | 位置 |
| --- | --- |
| 功能清单 | README「特性」 |
| 从零部署与初始化管理员 | README「从零到可用」 |
| 账户生命周期与权限 | README「账户与权限」、[api.md](api.md) |
| 登录限流、锁定与邮箱验证 | README「账户与权限」、[api.md](api.md) |
| CORS 白名单与环境变量 | README「从零到可用 → 部署提示」、[api.md](api.md) |
| 移动端账户/改密/会话 | [clients/README.md](../clients/README.md) |
| 管理后台 | README「管理后台」 |
| API 错误码、分页、幂等 | [api.md](api.md) |
| 技术架构与目录 | README「架构」「目录结构」 |
| 本地开发与单端口运行 | README「开发模式」 |
| 数据实体与字段 | README「数据模型与同步协议 → 实体」 |
| `seq` 游标、墓碑、LWW、幂等 | README「数据模型与同步协议」 |
| 生产部署（单二进制 / compose / systemd） | README「部署」 |
| 备份导出与导入规则 | README「导出与导入」 |
| 测试与 lint 结果 | README「AI 协作开发 → 测试与 lint 情况」 |
| 限制与待办 | README「已知限制」、发布说明「已知限制」 |

## 约定

- 版本号以根目录 `VERSION` 为唯一来源，发布时同步更新 `package.json` 与本目录下的发布说明。
- 发布说明按版本命名：`release-notes-v<major>.<minor>.<patch>.md`。
- 文档中的命令均在仓库根目录执行，除非另有说明。
