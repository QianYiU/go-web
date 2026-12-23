# B4 雪花 ID 实施方案

2026-12-15 · **[B4 已验收](progress/B4.md)** · [返回后端任务表](backend-implementation-plan.md#tasks)

选用 [github.com/bwmarrin/snowflake v0.3.0](https://github.com/bwmarrin/snowflake/blob/v0.3.0/snowflake.go#L93-L152) 生成候选 ID。Go 的 `internal/platform/snowflake` 负责校验和发放，PostgreSQL 负责记录节点归属和已预留的时间范围。每次发号只访问进程内状态，数据库按时间窗口更新。

**对业务的保证**　同一 Go 数据库内，各发号进程的 ID 互不重复。同一节点按发号顺序严格递增，允许跳号。跨节点不保证全局递增，也不能用 ID 推断事务提交顺序。数据库不可用时，最多用完已经确认的窗口。

## 1. ID 格式与接口

对照原项目的 `packages/snowflake/src/snowflake-generator.ts` 和 `apps/nest/src/database/snowflake-node-registration.ts`。以 `2024-01-01T00:00:00Z` 为起点，纪元值 `E = 1704067200000`，时间戳均为 Unix 毫秒。最高位固定为 0，剩余 63 位沿用 Nest 布局。

| 从高位到低位 | 位数 | 取值 |
| --- | ---: | --- |
| 时间差 | 41 | `timestamp - E`，时间戳上限为 `3903090455551` |
| 数据中心 | 5 | 0–31 |
| 工作节点 | 5 | 0–31 |
| 毫秒内序列 | 12 | 0–4095 |

库的 10 位节点号为 `(datacenterID << 5) | workerID`。启动时一次性设置库的 `Epoch`，固定 `NodeBits=10`、`StepBits=12`。库使用包级变量，构造节点需串行，运行期间禁止改配置。每个发号进程只创建一个活动实例。

| 使用方 | 接口与约定 |
| --- | --- |
| API、Worker、初始化命令 | 在进程入口调用 `Open(ctx, cfg, store)`，成功后注入业务模块，退出时调用 `Close(ctx) error`。迁移和只读管理命令不占用节点。 |
| 业务模块 | 只依赖 `NextID() (int64, error)`。失败时中止当前写操作并回滚事务。禁止直接调用第三方库或改用其他方式补号。 |
| 存储和 HTTP | PostgreSQL 用 `bigint`，Go 用正 `int64`。请求沿用 [httpx.ParseID](../server/internal/shared/httpx/httpx.go#L277)，响应输出十进制字符串。会话、上传等既有 UUID 规则不变。 |
| H1 健康检查 | 通过 `Status() Status` 读取进程快照。B4 不新增 HTTP 路由。 |

## 2. 节点独占与时间预留

复用 [snowflake_nodes](../server/db/migrations/00001_baseline.sql#L286) 和 [store.WithTxScope](../server/internal/platform/store/store.go)。Go 使用独立新库，写入时显式指定 `reservation_mode='database'`，必填的 `state_directory` 写空串。对遗留 `local` 记录拒绝接管和恢复，避免跳过尚未导入的本地预留。不改基线表，不依赖 Redis 或本地文件。

所有节点写操作都在独立短事务中完成，设置事务级 `synchronous_commit=on`、`lock_timeout=1s`、`statement_timeout=5s`，并用上下文限制连接等待。只在事务提交明确成功后更新内存。收到 SQL 的 `RETURNING` 结果仍须等待提交，不能把发号预留放进可能回滚的业务事务。

1. **领取节点时**生成随机 UUID 作为 `owner_token`。按 `(datacenter_id, worker_id)` 原子插入或有条件更新，仅允许领取新节点或已释放的数据库模式节点。记录主机、PID 和领取时间。冲突时启动失败，保留原记录。所有权没有 TTL。
2. **重启时跳过旧窗口**。领取时读回原 `reserved_until`，记为固定下界 `F`，空值取 `E - 1`。等系统时间达到 `F + 1` 后再创建库节点。等待可取消，最多 5 秒，超时或时间范围耗尽则停止启动。若领取提交结果未知或后续启动失败，按本次令牌尝试释放，释放未确认时报告人工恢复。
3. **首次预留**以当前毫秒为起点，预留含首尾的 1000 毫秒，目标为 `min(起点 + 999, 3903090455551)`。按节点和令牌更新 `reserved_until`，用 `GREATEST` 保证上限不倒退。确认提交后将返回值记为 `H`。只有窗口仍有效时才向业务开放。
4. **后台每 100 毫秒检查一次**，剩余不超过 500 毫秒时续订。同时最多一个续订事务。以系统时间、从创建节点时起按[单调时钟](https://pkg.go.dev/time#hdr-Monotonic_Clocks)推算的库时间和上次发放时间中的最大值为新起点，沿用首次预留规则。超出时间范围或领先系统时间超过 5000 毫秒时暂停扩窗。数据库操作期间不持有发号锁。
5. **续订超时、断连或提交结果未知时**保持原 `H`，下次检查重试，旧窗口耗尽即拒绝发号。按令牌续订影响零行表示所有权已丢失，本实例永久停发。已关闭或失去所有权的实例忽略迟到的成功响应。

例如某节点从时间戳 `T` 预留到 `T + 999`，实际只用到 `T + 400`。它在 `T + 500` 重启时，仍须等到 `T + 1000` 并提交新窗口才能发号。这样，两次运行能发放的时间范围不会重叠。

## 3. 每次发号如何校验

[上游 Generate](https://github.com/bwmarrin/snowflake/blob/v0.3.0/snowflake.go#L115-L152) 在内部取时，序列耗尽时会等到下一毫秒。即使调用前仍在预留范围内，返回的候选也可能跨过上限。因此将生成、校验、记录最后发放值作为一个串行操作，与停发和更新内存上限同步。

1. 确认实例仍可发号、系统时间在合法范围内、窗口未耗尽。取候选 `id`，从正整数解出 `t = E + (id >> 22)` 和 `node = (id >> 12) & 1023`。
2. **返回前重新读取系统时间并检查 `F < t <= H`**。同时要求节点匹配、`id > lastReturnedID`、系统时间处于 `[E, H]`，且候选时间领先系统时间不超过 5000 毫秒。只有全部通过才更新最后发放值、增加 `generatedTotal` 并返回。
3. 候选时间或系统时间超过 `H` 时丢弃候选并返回 `RESERVATION_EXHAUSTED`，等续订确认后再接受新请求。回拨超限返回 `CLOCK_DRIFT`，恢复到允许范围后再发号。候选落入旧窗口、节点错误、重复、倒序或时间溢出时停发并告警。任何失败候选都不能进入业务表、响应或队列。

**与 Nest 的差异**　快速重启可能需要等待旧窗口结束，时钟正常时这段等待通常不超过 1 秒。单毫秒第 4097 次请求会等待库时钟推进。系统时间前跳时，库按单调时钟计时，ID 中的时间可能落后。校验失败可能消耗库内序列，业务会看到跳号。若后续必须完全复现 Nest 的逻辑时钟和失败不耗序列行为，只更换包内候选生成器，沿用节点管理和业务接口。运行中不自动切换算法。

## 4. 配置、停机与恢复

- `SNOWFLAKE_DATACENTER_ID` 和 `SNOWFLAKE_WORKER_ID` 均校验为 0–31 的整数。开发示例分别给 API、Worker、初始化命令分配 `(1,1)`、`(1,2)`、`(1,3)`。生产逐实例配置，同库同时运行的副本各用不同组合。滚动发布若复用同一组合，须先停止旧实例并释放节点。
- 先停止接收请求或任务，等待在途业务结束。随后 `Close` 禁止新发号、停止续订、等待在途续订结束，再按当前令牌清空所有者并写入释放时间，最后关闭连接池。保留 `reserved_until`。释放失败后可按原令牌重试，不能重新开放发号。
- `make snowflake-status` 只读列出节点、主机、PID、令牌、领取和释放时间、预留上限。异常退出后，运维人员确认旧进程已停止，再执行 `recover --datacenter <d> --worker <w> --owner-token <uuid> --confirm-owner-stopped`。缺确认、令牌不符或模式不符均拒绝。恢复仅释放指定所有者，保留完整预留上限。
- 备份恢复或故障切换时，先隔离旧主库，阻断旧发号进程写入节点表，确认只有一个可写主库。再逐节点核对最终预留上限，复用节点前确认旧进程已停止。[PostgreSQL 同步提交](https://www.postgresql.org/docs/18/runtime-config-wal.html#GUC-SYNCHRONOUS-COMMIT)不能保证异步副本已经收到写入。无法确认历史上限时禁用受影响的节点组合，改用从未使用的组合。

H1 从快照返回 `status`、`generatedTotal`、`failures`、`clockDriftMs`、`remainingMs`、`reservationsTotal`、`reservationFailures`、`reservationDurationMs`、`lastErrorCode`。根据运行状态、时钟和剩余窗口判断可用性，检查本身不生成 ID、不续订。公开接口和常规日志不输出令牌、主机与数据库错误详情。`/api/health/snowflake` 以 200 报告 `up` 或 `down`。发号不可用时 `/api/health` 与 `/api/health/readiness` 返回 503，存活检查和 Go 原有的 `/api/ready` 保持独立。

## 5. 实现顺序与验收

1. 在 `server/internal/platform/snowflake` 封装固定版本的库，先用可替换的候选来源和时钟覆盖校验边界，再用真实库验证并发和位布局。固定样例来自 Nest 的 `packages/snowflake/test/snowflake.spec.ts` 及同版生成器，Go 测试不依赖相邻仓库。
2. 在 `server/db/queries/snowflake.sql` 增加领取、续订、释放和查询，执行 `make sqlc`。实现节点生命周期和管理命令，对照 Nest 的 `apps/nest/test/snowflake-node.integration.ts` 验证故障场景。
3. 在 `internal/platform/config`、环境样例、API 入口和 Makefile 接入配置、启动、停机和测试。API、邮件 Worker 和 B7 已接入，H1 接健康接口。将发号集成测试加入现有 `make test-integration` 的显式包列表，复用隔离测试库和随机 schema。

| Unix 毫秒 | 数据中心 | 工作节点 | 序列 | 期望十进制 ID |
| ---: | ---: | ---: | ---: | ---: |
| 1704067200001 | 0 | 0 | 0 | `4194304` |
| 1710000000000 | 23 | 17 | 1 | `24883966774284289` |
| 3903090455551 | 31 | 31 | 4095 | `9223372036854775807` |

| 验收场景 | 通过条件 |
| --- | --- |
| 格式与并发 | 三组样例逐位一致，拒绝非法节点和非正 ID。真实库并发无重复，多节点同毫秒互不冲突。验证序列 4095 到下一毫秒及 41 位时间上限。 |
| 时间边界 | 覆盖 `F`、`F+1`、`H`、`H+1`，含调用期间跨窗、系统时间前跳、回拨 5000 和 5001 毫秒。未确认上限外返回的 ID 数必须为零。 |
| 真实 PostgreSQL | 两进程争同一节点仅一个成功。验证预留事务回滚、提交后响应丢失、续订失败至耗尽及恢复、所有权变更后停发。 |
| 停机与恢复 | 正常释放、进程崩溃、缺确认或旧令牌恢复、迟到续订与关闭竞争。新进程首个 ID 时间严格大于旧上限，旧进程不能改写新所有者。 |
| 接入与交接 | 状态读取不改变发号计数，业务回滚不回收 ID。运行 `make check`、`make test-race`、`make test-integration`、`make build`，结果见[第二批验收记录](progress/batch2.md)。 |

[X2 部署恢复演练](progress/X2.md)已验证主库切换。恢复前隔离旧主库，模拟备份缺少最近一次已提交预留，检测到旧节点 1 的水位倒退后换用未使用过的节点 4。
