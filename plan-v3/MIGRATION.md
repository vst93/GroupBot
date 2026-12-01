# 已有项目迁移
先建立分支/备份，记录 git status、测试、schema、实际执行路径与用户配置；不删除未提交修改。列出 keep/refactor/remove/unknown 和证据。复用 Go 身份、组、消息、记忆、任务、权限、UI、SQLite；保留原有用户数据。

替换 SDK Worker/统一 Runtime 为薄 Pi RPC 端口；将原 Context Assembler 改为增量投递，移除重复历史注入和强制摘要；Brain/Hands 或动态分流若存在则停用。旧会话不得伪造为可恢复原生 Session：验证格式及兼容性，不能恢复时保留只读归档与最小授权检查点，显式告知用户。

先新增并行验证路径（测试环境），再按迁移脚本转换 profile/session refs/delivery 状态；备份 SQLite 及相关文件，dry run、数量/外键/权限核对、回滚演练。禁止同一 Session 同时由新旧执行器写入。切换前暂停组、确认进程停止、核对未完成任务和外部副作用；未知状态不得自动重跑。通过验收后移除废弃代码。当前源码未提供，本文件是迁移要求而非已完成审计。
