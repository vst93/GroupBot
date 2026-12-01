> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0008：停机一致性备份与原子恢复

状态：已实现并通过本切片检查。该实现满足 P0 A21 的本地自托管边界；在线热备、远程对象存储、增量备份、密钥托管和生产灾备编排不在当前范围。

## 一致性模型

`groupbot backup` 是显式停机备份。命令先读取持久配置，再尝试取得 SQLite 单实例锁；服务仍在运行或另一个备份占用数据目录时立即失败，不复制一个正在变化的数据库。持锁期间执行 WAL `TRUNCATE` checkpoint 和 SQLite `integrity_check`，随后复制主数据库；Pi 原生 receipt、JSONL 和 Session 文件在同一个持锁窗口内归档。备份不会自动停止服务，也不把 Worker 进程隔离冒充在线快照协议。

归档使用 gzip tar，第一项为版本化 manifest。manifest 记录创建时间、每个文件的相对路径、大小和 SHA-256，以及被排除的外部 workspace 数量。写归档时再次核对文件身份、大小及哈希，检测扫描后替换、symlink 或并发变化。临时归档为 0600，fsync 后原子 rename；已存在的输出拒绝覆盖，输出物理路径不能位于数据目录中。

## 包含与排除

当前格式 1 包含：

- `config.json` 和 `owner.token`；token 仍为 0600，不打印到终端。
- checkpoint 后的 `data/groupbot.db`，其中包括消息、事件、Task、授权记录、记忆、审计和 usage。
- `runtimes/` 下的普通文件，包括 Pi 的已提交快照与 receipt。

外部 workspace 的**授权记录和绝对路径**在 SQLite 中保留，但目录内容不进入归档。manifest 明确 `external_workspaces_included=false` 及记录数量；恢复后这些授权仍指向原路径，路径缺失或身份变化时既有写入保护会拒绝使用。构建后的 Pi Worker、模型 Provider、环境变量凭证、外部 workspace、日志和本项目源码不由数据备份接管。配置中的 `pi_worker` 路径会保留，但恢复校验不要求另一台机器立刻存在该可执行文件；正常启动仍严格检查。

## 原子恢复与输入防护

`groupbot restore` 只接受不存在的目标数据目录，绝不覆盖现有安装。输入必须是普通文件且不超过 4 GiB；manifest 不超过 1 MiB、文件数不超过 100000、单文件不超过 1 GiB。恢复拒绝绝对路径、`..`、反斜线、重复项、未声明项、缺项、symlink/hardlink/设备等非普通文件、大小或 SHA-256 不匹配、未知 manifest 字段和不支持的格式版本。

文件先写入目标同级的 0700 staging 目录，全部按 0600 创建并 fsync。随后离线校验配置和 owner token，打开 SQLite 执行迁移、workspace scope 对账、checkpoint 与完整性检查；任一步失败都会删除 staging，目标目录保持不存在。全部通过后才原子 rename 为目标并 fsync 父目录。恢复命令不会连接 Provider 或启动模型请求。

## 验证与限制

测试覆盖消息、记忆、配置、owner token、workspace 授权记录和 Pi runtime 文件的往返恢复；活跃服务锁冲突；runtime symlink；输出覆盖；路径穿越；tar link；checksum 篡改；损坏数据库；失败恢复不安装目标。真实二进制冒烟在服务停止后备份到新归档、恢复到新数据目录、重新启动服务，并继续恢复原生 Pi Session；外部 workspace 内容未复制。

这不是在线热备。若宿主上有不受 GroupBot 管理的进程直接改写私有目录或遗留孤儿 Worker，应用锁不能提供操作系统级全局冻结。备份文件包含 owner token、聊天、记忆和 Runtime 状态，必须按高敏感数据保护；当前没有内置加密，应依赖受控存储或外层加密。恢复保留原 owner token，迁移到不同信任域后应由后续凭证轮换能力处理。
