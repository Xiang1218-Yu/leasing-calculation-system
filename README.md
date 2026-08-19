# 租赁结算系统

一个面向露营装备租赁的 Go 服务：管理商品与用户，创建租赁单，收取押金，计算租金与逾期罚金，并在归还时结算与回补库存。

## 目录

- `cmd/server`：HTTP 服务入口与路由。
- `internal/domain`：租赁、商品、押金和日期等领域模型与规则。
- `internal/service`：商品、用户、租赁、逾期罚金等业务服务。
- `internal/store`：基于 JSON 文件的本地持久化。

## 构建、测试与运行

```bash
go build ./...
go test ./...
go run ./cmd/server
```

默认监听 `:8080`，数据文件默认写入 `./data/leasing.json`。可使用下列环境变量覆盖：

- `ADDR`：监听地址。
- `DATA_FILE`：JSON 数据文件路径。
- `SEED_DEMO`：设为 `1` 时写入演示商品和用户。
