# A0 用户授权投影

2026-12-15 · accessview · [第三批进度](batch3.md)

对照 Nest 的 `UserService.getUserWithRelations`、`UserProfileService.getProfileWithAccess`、`MenuService.getUserMenuTree`、`buildIndexedTree` 和 shared 的 `RelationItem`、`MenuResponse`、`CurrentUserWithAccess`。实现见 [accessview](../../server/internal/modules/iam/accessview/) 和 [查询](../../server/db/queries/accessview.sql)。

## 接入

- A1 按需调用 `accessview.Load(ctx, q, userID)`，将 `Relations` 嵌入用户资料。默认资料不带授权字段。需要一致快照时，在同一只读 `pgx.RepeatableRead` 事务中查询资料并传入事务的 `*db.Queries`。调用前由 B6 核实主体及会话，安全决策仍由 B6 执行。
- R2 用 `accessview.UserMenu(ctx, q, userID)` 单独查询用户菜单。管理树可将包含停用项的行传给 `BuildMenuTree([]db.Menu)`，单条详情用 `MenuResponse(db.Menu)`。
- 仅启用角色可授予权限和菜单，关联项各按自身状态过滤并去重。无有效角色时三个字段都返回空数组。原角色和权限查询没有显式排序，Go 按数值 ID 升序稳定输出。菜单各级按 `order`、数值 ID 升序排列，保留隐藏和禁用标志。缺少父级、父级停用或没有根的环不会出现在用户树中。

## 验证

在 server 下执行 `mise exec -- go test -race -count=1 -v ./internal/modules/iam/accessview -run '^(TestMenuTree|TestProjectionJSON)$'` 通过。覆盖同序 ID、重复节点、自引用、环、缺父、最大整数 ID、UTC 毫秒、权限字符串切分、可选字段省略和空值。

`TestSeededAccessPostgres` 使用隔离 schema 初始化自定义管理员，核对 54 个权限、24 个菜单、隐藏详情页、多角色去重、停用与清空授权，以及用户菜单与资料投影一致性。真实库验证由主 Agent 统一执行，结果见第三批进度。HTTP 接入由 A1 和 R2 负责。
