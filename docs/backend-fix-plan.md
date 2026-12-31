# 后端修复方案

**复查基线**　`32ddff3`　**修复起点**　`f2b0f8d`　**追加复查基线**　`df9f75d`　**状态**　原计划 9 项和复查发现的 6 个问题已修复，尚未发布。原有 [27 项实施计划](backend-implementation-plan.md) 和 W1 浏览器验收结果保留。

下表保留原计划的批次编号。两批改动已在同一个候选版本中整体验收，沿用现有表结构、路由、成功响应和权限码，无需数据库迁移。详见[验收记录](#verification)。

| 批次 | 调度 | 文件 | 账户、授权与审计 |
| --- | --- | --- | --- |
| 第一批 | 1 纠正重叠判断 | 2 慢速下载 | 3 保全授权审计，4 校验菜单移父 |
| 第二批 | 5 回拨去重，8 保留到期执行，9 延长历史去重保护 | 6 中断后恢复分片 | 7 统一个人资料的授权快照 |

调度模块的第 1、9 项共用运行终态和去重记录，第 5、8 项共用 Cron 计算逻辑。下文保留原始现象和验收条件。

## 第一批

### 1. 只有另一次执行持有有效租约时才跳过

**现象**　编辑事务和 Worker 共用任务锁。版本冲突的编辑返回 409 并回滚，唯一排队的运行却被标记为 `SKIPPED / OVERLAP`，尝试次数为 0。

**改动**　[Worker 消费](../server/internal/modules/scheduler/worker/process.go)、[运行认领](../server/internal/modules/scheduler/run/execution.go)、[运行 SQL](../server/db/queries/scheduler_run.sql)。

1. 未取得会话锁和认领返回 `ErrOverlap` 两条路径共用一次事务判断。按定义、运行记录的顺序加锁，沿用任务 ID、版本和执行键校验。
2. 在条件更新里同时确认目标仍可跳过，且同一任务存在另一条 ID 不同、状态为 `RUNNING`、租约按数据库时钟尚未过期的记录。只有更新成功才写终态、去重记录和任务最近运行状态。
3. 没有有效的其他执行时保留原状态，结束本次消息处理。由[现有对账](../server/internal/modules/scheduler/worker/outbox.go)按原运行 ID、执行键和队列任务 ID 恢复。队列配置为 `MaxRetry(0)`，恢复不依赖队列自动重试。执行器仍须同时取得会话锁和租约。
4. [定义变更](../server/internal/modules/scheduler/definition/service.go)在授权、版本校验后锁住任务的运行中记录，再按数据库时钟判断租约。会话锁连接断开后，活租约仍阻止修改、停用和删除，返回 409。若心跳尚未提交，等待它提交后重新判断。

**验收**　编辑 409 回滚后，经过一次可用的对账周期，原记录成功且执行器只调用一次。编辑成功沿用旧版本失效原因。同一消息重复送达不跳过自身。另一条运行确实持有有效租约时仍跳过。锁丢失但租约未过期、租约已过期但锁未释放都不能并行执行。

### 2. 下载按写入进度延长超时

**现象**　按 256 KiB/s 下载 12,582,939 字节，服务先发 200，再因全局 30 秒写期限中断。两次复现分别收到 9,119,288 和 9,592,312 字节。

**改动**　[下载入口](../server/internal/modules/files/routes.go)、[分块传输](../server/internal/modules/files/download.go)、[请求取消参考](../server/internal/modules/files/http.go)、[API 关闭流程](../server/cmd/api/main.go)。

1. 仅在鉴权、归属检查和打开文件成功后覆盖下载响应的写期限，首次设置放在提交 200 前。保留普通 API 的读写期限、上传专用期限和现有响应头。
2. 用 4 KiB 缓冲区分块传输，严格限制为文件声明长度。初始写期限为 30 秒。通过 Gin 写出内容，取得底层 `FlushError` 的结果，成功写入并刷新后再续期。TCP 可能在对端读取本地缓冲期间持续通告零窗口，因此按每 512 字节增加 1 秒宽限，扣除已经过的时间，额外宽限最多 60 秒。单次阻塞上限为 90 秒，阻塞期间没有新的宽限。处理短写、刷新失败和客户端断开，响应已开始时仅终止流并记录传输结果，避免混入 JSON。
3. 请求取消时将写期限推进到当前时间，打断阻塞写入。取消和续期需互斥，处理器返回前等待取消回调退出，保持现有优雅关闭顺序。记录预期字节数、实际写入数和中断原因，省略文件路径和正文。

**验收**　真实 TCP 客户端持续限速超过 30 秒仍收到完整内容，核对字节数和摘要。另测完全停读产生背压、主动取消、关闭服务、复用连接上的下一请求和普通 API 超时。直连与经代理各测一次。

**范围**　本批维持 200 全量下载，暂不增加 Range、206 或 416。[私有图片请求](../web/src/api/services/fileService.ts)单独使用 60 秒无进度超时。[头像组件](../web/src/components/upload/use-private-avatar.ts)在切换用户、变更图片或卸载时取消旧请求。头像服务用同一个控制器处理上层取消和超时，完成后清理计时器及监听器，兼容没有 `AbortSignal.any` 的浏览器。[Axios 全局默认值](../web/src/api/apiClient.ts)仍为 50 秒。

### 3. 完整保存角色授权审计

**现象**　授予 100 个 19 位权限 ID 后，`operation_logs.params` 只留下前 2,000 个字符，部分授权明细丢失，JSON 无法解析。

**改动**　[授权事件](../server/internal/modules/iam/role/access.go)、[脱敏](../server/internal/shared/auditwrite/sanitize.go)、[审计写入](../server/internal/shared/auditwrite/writer.go)。

- 事务内 `Writer.Security` 继续通过 `securityParams` 补目标 ID、递归脱敏和序列化。将完整结果写入现有 `text` 列，移除对已序列化 JSON 的字符切片。保留字符串 ID 和原有审计失败整笔回滚规则。
- 普通请求日志仍仅记字段名。若超过原长度上限，按完整字段裁减后重新编码并标记省略数量，确保有效 JSON。响应摘要也按结构控制长度。保留现有分类、留存和脱敏规则。
- 已截断的历史记录无法从当前授权准确还原。只统计受影响记录并保留原文，不用今天的权限覆盖历史事实。

**验收**　核对数据库与日志 API 中的内容都能解析，实际授予的权限、菜单及补齐的祖先 ID 集合完整一致。覆盖多字节文本、敏感字段、普通日志长度边界和审计写入失败时的事务回滚。

### 4. 移动菜单前检查已有角色能否访问新父级

**冲突处理**　新父级缺少授权时返回 409，提示“部分角色尚未获授目标父级菜单，请先调整角色授权后再移动”。不自动为任何角色增加访问范围，也不自动删除原父级授权。

**改动**　[菜单写入](../server/internal/modules/iam/menu/service.go)、[菜单 SQL](../server/db/queries/menu.sql)、[角色授权校验](../server/internal/modules/iam/role/validate.go)。

1. 复用当前策略锁和菜单树锁。仅在父级实际变化且目标非根时，完成父级存在性和防环校验后，再做授权检查。
2. 复用 [checkParent](../server/internal/modules/iam/menu/validate.go) 已校验的新祖先链，用递归查询找出移动节点及全部后代。按角色检查，凡已获授子树中任一节点的角色，都必须在自身 `role_menus` 中具备完整的新祖先链。包含停用和暂未分配给用户的角色，避免按用户合并多角色后漏判。
3. 检查和更新放在同一事务内。冲突时整笔回滚，返回统一错误，不列出角色明细。保留 `parentId` 省略或空串时不改父级、显式 `null` 时移到根级的行为。目标菜单自身的启停和隐藏规则保持不变。上线前另列出已有缺祖先的角色和菜单，按现有授权流程处置。

**验收**　角色只持有 A 和 A 下的 C，把 C 移入 B 时返回 409。原树、授权和用户导航不变。先给该角色授予 B 后再移动成功，`GET /menu` 与 `GET /auth/me?includeAccess=true` 均展示 B 下的 C。覆盖整棵子树、并发改授权、移到根级、部分更新和浏览器冲突提示。

## 第二批

### 5. 夏令时回拨后恢复，固定时间的任务只执行一次

**改动**　[共享 Cron 计算](../server/internal/modules/scheduler/core/cron.go)、[Worker 补跑](../server/internal/modules/scheduler/worker/schedule.go)。

在 `Schedule.Next` 入口同时处理起点已落在第二段重复时间内的情况。用时区区间起点和切换前后的实际偏移差计算重复范围。仅对限定小时的表达式跳过第二段，保留重复区间结束时刻的合法候选。继续使用同一算法做预览和实际调度，保留逐小时、逐分钟任务在两个重复小时内的执行语义。

旧版持久化的游标可能已指向第二段。Worker 在定义锁内对两个对应时刻生成同任务、同版本的执行键，一次查询运行记录和去重记录。任一存在就只推进游标，允许按相反顺序恢复。两者均无记录时保留原时刻补跑。去重受第 9 项的保留期限制。

**验收**　纽约每日 01:30 的任务在 2026-11-01 06:10 UTC 恢复，只补跑 05:30 UTC 的一次，下一次为 11 月 2 日 06:30 UTC。断言执行器调用一次、仅一条成功记录。另测重复区间起止秒、半小时回拨、春季跳时及上海时区。

### 6. 进程中断后立即恢复可确认的分片

**改动**　[存储发布](../server/internal/platform/filestore/store.go)、[硬链接恢复](../server/internal/platform/filestore/recovery.go)、[分片上传与合并](../server/internal/modules/files/upload.go)、[后台清理](../server/internal/modules/files/cleanup.go)。

1. 保留现有硬链接发布的不可覆盖特性。在 `withUpload` 校验所有者、会话和锁之后，进度查询、同索引重传和直接合并共用恢复逻辑，支持修复部署前已经留下的文件。
2. 仅当正式分片是合法普通文件、大小符合预期且链接数恰为 2 时才查找临时名。仅在私有根目录内按批查找合法的 `temp-UUID` 普通文件，用 `os.SameFile` 确认两者指向同一文件。删除前复查，仅解除匹配的临时名。再确认正式文件未变、链接数为 1，并同步目录。若清理进程已移除临时名，复查正式文件后再继续。
3. 同一次操作中的异常分片共用一轮扫描，支持取消。正常路径不扫描目录。无法确认来源的多链接文件、符号链接仍拒绝。已存在的同内容分片重传要补做目录同步，失败不能返回成功。
4. 每次返回非空进度前，在上传锁内收集完合法分片后同步一次目录。即使上次已解除临时链接、换进程重试或清理线程还没完成同步，也要独立确认。同步失败返回错误，不报告分片索引。

**验收**　分别从中断后的磁盘状态开始，重开存储后直接查进度、重传、合并都能恢复，无需等待临时文件过期。同内容重试成功，不同内容返回 409，最终文件摘要正确。另测未知链接、并发清理、目录同步失败与取消，确认不会误删或覆盖原文件。

### 7. 保存资料时一次读取完整授权

**改动**　[资料事务](../server/internal/modules/iam/account/profile.go)、[授权加载](../server/internal/modules/iam/accessview/service.go)、[授权 SQL](../server/db/queries/accessview.sql)。

保留 `PUT /auth/me` 的读已提交事务、账户和会话锁、主体复核及同事务审计。将 `accessview.Load` 的三次查询合并为一条 SQL，从同一组启用角色用 `UNION ALL` 读取角色、权限和菜单。三类时间列直接由 pgx 读取，避免 JSON 日期解析拒绝 PostgreSQL 允许的五位年份等存量值。权限和菜单先去重，避免多表直接联接导致行数相乘。复用 Go 菜单树构建，保留空数组、排序、时间格式和字符串 ID。含授权的 GET 复用加载逻辑，保留原有只读快照事务。

**验收**　由第二个数据库连接分别在新查询开始前、结束后提交替换授权。若旧授权为权限 [1, 2] 和一个菜单根，新授权为权限 [3] 和空菜单，则 PUT 只能返回其中一个完整版本。随后 GET 返回新版本，资料和一条成功审计均已提交。再测多角色共享权限、停用角色和无角色用户。

### 8. 算不出下次时间时保留已到期的执行

**改动**　[Cron 搜索上限](../server/internal/modules/scheduler/core/cron_test.go)、[调度事务](../server/internal/modules/scheduler/worker/schedule.go)、[对账查询](../server/db/queries/scheduler_worker.sql)。

- 将搜索达到 10,000 步上限与非法表达式、无效日期区分开，保留原有搜索上限和预览必须完整返回五次的约定。仅对已通过校验、有有效到期时间的任务处理这一特定错误。
- 仍在同一事务内提交本次运行快照、唯一的 `ENQUEUE` 事件，以及 `next_run_at = NULL`、`sync_status = FAILED`。保持任务启用和版本不变。已有去重记录时只处理游标。发号、数据库、快照或事件写入失败仍回滚整个事务。
- 空游标退出每秒到期扫描。沿用 30 秒对账周期，在定义行锁内核对版本与启停状态，仅从数据库当前时间重算未来游标。仍超限时保持原状态，避免重复写入和逐轮刷错。恢复后写入未来时间和 `SYNCED`。下次计划失败不能覆盖本次运行结果。

**验收**　UTC 表达式 `0 0 * 2 TUE#5` 在 2028-02-29 到期。模拟到期后 1 秒，断言一条运行、一条事件，且执行器可以完成。重复扫描、重投定义事件和重启均不增加本次执行。将测试时钟移至能算出下一次的日期，验证自动恢复。保留原有 `TestNestSparseSchedules`。

### 9. 删除运行详情后重新计算去重保护期

**改动**　[单删和批量清理](../server/db/queries/scheduler_run.sql)、[去重记录清理](../server/db/queries/scheduler_worker.sql)、[单删事务](../server/internal/modules/scheduler/run/retention.go)。

删除非手动终态详情时，按执行键插入去重记录。已有同键记录时只刷新保留起点 `created_at`，保留原始完成时间、运行 ID 和终态。把这项操作和删除详情放在同一事务。普通完成或延迟消息重放不延长保留期。清理过期去重记录时对候选行加锁并跳过已锁行，在删除时复核过期条件，防止并发删除刚刷新的记录。沿用已有索引和保留期配置。

**验收**　分别用单删、批量清理处理 31 天前的详情与同龄去重记录。默认 30 天保留期下立即清理并恢复旧游标，只推进游标，不产生第二条运行或事件。完整保护期过后可清理。并发清理、事务回滚、手动记录和非终态记录保持现有约束。

## 回归测试与交付

<a id="verification"></a>
### 验收记录

#### 对 `df9f75d` 的追加复查

复查覆盖原计划 9 项。以下 6 个问题已在修复前复现，并已加入仓库内的回归测试。无需数据库迁移。

| 复查问题 | 新增或扩充的正式回归 |
| --- | --- |
| 1. 会话锁断开后变更定义 | [断开真实持锁连接](../server/internal/modules/scheduler/worker/integration_test.go)后验证三种变更均被拒绝，原运行可恢复。[心跳竞争](../server/internal/modules/scheduler/worker/overlap_integration_test.go)验证等待续租提交及真正过期后可编辑。 |
| 2. 持久化的回拨游标 | [时区边界](../server/internal/modules/scheduler/core/cron_test.go)与[旧游标恢复](../server/internal/modules/scheduler/worker/schedule_integration_test.go)覆盖双向恢复、半小时回拨、归档、排队、旧版本、逐小时及无历史的补跑。 |
| 3. 极慢下载 | [无缓冲连接](../server/internal/modules/files/download_test.go)用虚拟时钟以 512 B/s 收完 128 KiB，并核对期限上限。[真实 TCP](../server/internal/modules/files/slow_download_integration_test.go)每 500 毫秒读取 256 字节，持续 68 秒后全速收完 8 MiB，校验 SHA-256。 |
| 4. 分片同步失败后提前确认 | [故障注入](../server/internal/platform/filestore/recovery_test.go)验证连续失败、重开存储与清理线程尚未完成同步。未模拟物理掉电。 |
| 5. 授权时间戳导致资料接口失败 | [资料接口](../server/internal/modules/iam/auth/profile_integration_test.go)验证 GET 与 PUT 的五位年份、公元前、极值、无穷和正常毫秒输出，以及资料提交。沿用既有服务端格式，前端通用 Zod 日期约束仍仅接受四位年份。 |
| 6. 旧浏览器私有头像失败 | [Chrome](../web/tests/browser.mjs)在禁用 `AbortSignal.any` 后，验证真实图片下载、已发出的请求取消和调用前取消。 |

**下载边界**　客户端读取本地缓冲的进度对服务器不可见。TCP 窗口持续关闭到写期限仍会中止，避免停读连接无限占用资源。取消和关停仍会主动打断阻塞写入。

**本地验证**　2026-12-31 复用隔离的 PostgreSQL 和 Redis，将 `GO_WEB_TEST_PREVIOUS_BIN` 指向由 `df9f75d` 构建的二进制目录，运行 `make test-integration`。开启竞态检测的 44 个包、227 项顶层测试通过，跳过 0 项。API 和 Worker 升级回退演练、直连与代理下载均通过。另选 12 项关键回归连续运行 3 次，36 次均通过。

`make check`、`GO_WEB_CONTRACT_STRICT=1 make test-contract`、`make test-web-contract`、`make web-check`、Vite 生产构建及 `make test-browser` 通过。101 条路由匹配，前端 12 项测试和 Chrome 10 个场景通过。

#### 首轮验收记录（`df9f75d`，下列镜像不含追加修复）

2026-12-31 在本地运行 `make sqlc`、`make check`、`GO_WEB_CONTRACT_STRICT=1 make test-contract`、`make test-web-contract` 和 `make web-check`，全部通过。101 条目标路由全部匹配，前端 12 项测试通过，Vite 生产构建通过。对照 11 个临时复现用例，正式回归覆盖下列场景，无需外部复现包。

| 项目 | 正式用例与结果 |
| --- | --- |
| 1 | [编辑冲突与租约](../server/internal/modules/scheduler/worker/overlap_integration_test.go)验证编辑 409 回滚后一次对账恢复原运行，调用一次。编辑成功、重复投递、锁与租约分别丢失的行为符合预期。 |
| 2 | [真实进程](../server/test/e2e/file_restart_test.go)以 256 KiB/s 直连和经 Go 反向代理下载，均约 48 秒收齐 12,582,939 字节，SHA-256 一致。[传输测试](../server/internal/modules/files/download_test.go)覆盖停读、断开、关闭、短写、刷新失败、连接复用和普通接口超时。 |
| 3 | [授权日志](../server/internal/modules/iam/role/http_integration_test.go)核对实际授权、数据库及日志 API 的 100 个权限和 103 个菜单 ID，含两级自动补齐的祖先。[审计测试](../server/internal/shared/auditwrite/writer_test.go)覆盖多字节、脱敏和 2,000 字符边界。 |
| 4 | [菜单事务](../server/internal/modules/iam/menu/integration_test.go)验证按角色校验整棵子树、冲突回滚、并发授权、补齐后移动和两种导航响应。[Chrome](../web/tests/browser.mjs)验证 409 提示及刷新后原树不变。 |
| 5 | [预览](../server/internal/modules/scheduler/core/cron_test.go)覆盖纽约、豪勋爵岛和上海。[补跑](../server/internal/modules/scheduler/worker/schedule_integration_test.go)从纽约第二段 01:10 恢复，仅执行一次，下一游标为次日 06:30 UTC。 |
| 6 | [独立入口](../server/internal/modules/files/upload_recovery_integration_test.go)验证重开后查进度、同内容与冲突重传、直接合并。[存储测试](../server/internal/platform/filestore/recovery_test.go)覆盖来源不明的链接、取消、清理竞争、分批扫描和目录同步失败。真实 API 重启后也验证了残留双链接恢复。 |
| 7 | [资料快照](../server/internal/modules/iam/auth/profile_integration_test.go)在授权查询前后分别由另一连接提交，PUT 只返回对应的完整版本，后续 GET 返回新授权，资料和一次成功审计均已提交。 |
| 8 | [稀疏调度](../server/internal/modules/scheduler/worker/schedule_integration_test.go)在搜索超限时保留到期运行和唯一事件，重启与重投未重复创建。模拟时钟推进后游标恢复至 2056-02-29，写入失败整笔回滚。 |
| 9 | [保留期边界](../server/internal/modules/scheduler/worker/retention_integration_test.go)验证单删和批清重置保护期、并发清理跳锁、事务回滚、旧游标恢复，满 30 天仍受保护，再过 1 微秒可清理。 |

按照 [README](../README.md#集成测试) 复用 PostgreSQL 专用库、随机 schema 和 Redis 9、10 的隔离前缀。`make test-integration` 启用竞态检测，44 个包、217 项顶层测试通过，跳过 0 项。原有 195 项基础上新增调度 7 项、文件与请求日志 10 项、账户授权与审计 5 项。`make test-browser` 的原有 8 个场景和新增菜单冲突场景均通过。

[进程演练](../server/test/e2e/scheduler_test.go)使用 `f2b0f8d` 构建的旧 API 创建任务，切换至候选 API 和两个 Worker 执行。停机后用旧 API 与 Worker 消费候选版本留下的待执行任务并读取定时执行结果，核对运行 ID、执行键、队列任务 ID、尝试次数和节点释放。复跑时将 `GO_WEB_TEST_PREVIOUS_BIN` 指向包含旧版 `api`、`worker` 的绝对目录，运行 `make test-integration`。省略该变量时执行同版本重启测试。

本机已用 `make image-offline` 构建候选镜像 `go-web-server:fix9-f2b0f8d` 和回退镜像 `go-web-server:baseline-f2b0f8d`。上述演练使用本机二进制。镜像未推送，未变更线上实例。

### 发布与回退

- **存量核查**　[只读核查脚本](../deploy/backend-fix-preflight.sql)在本机开发库返回 0 组缺祖先授权、0 条无法解析的审计参数或结果、0 条重叠跳过记录。上线前需对目标库另行运行 `psql -X -v ON_ERROR_STOP=1 -f deploy/backend-fix-preflight.sql`，用正常授权流程修复缺失项。已跳过任务要核查副作用后再决定是否补跑，禁止依据 `OVERLAP` 批量重放。已经消失的去重记录和审计明细无法凭当前状态可靠重建。
- **发布**　按[现有部署配置](../deploy/compose.yaml)为每批保留版本化镜像，API 和 Worker 使用同一版本。优雅停止旧实例并确认节点释放，尽量缩短不同版本 Worker 并存时间。验证就绪探针、一次手动任务、一次正常授权和一个文件的完整下载。
- **异常处理**　跟踪下载中断、排队时长、重叠跳过、计划同步失败和菜单冲突。如出现新的重复执行、授权与审计不一致或文件损坏，暂停发布，保留现场记录并将 API 和 Worker 一起回退至上一批已验证镜像。保留数据库、队列及上传卷。回退不会撤销已执行的任务或恢复已丢失的数据。
