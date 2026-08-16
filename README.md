# 休假额度服务

这是一个内存型 Go HTTP 服务，用半天作为最小计量单位，按员工、假种和年度维护额度。它支持年度上限与月度累积、申请预占、审批扣减、待审撤回释放，以及年度结束后的限额结转。工作日历可替换，周末、法定假日和调休工作日均可精确参与计算。

## 本地运行

项目需要 Go 1.26.5 工具链，但 `go.mod` 的语言版本固定为 Go 1.21。

```bash
GOTOOLCHAIN=local go test ./...
GOTOOLCHAIN=local go run ./cmd/leavequota
```

服务默认监听 `:8080`，可通过版本控制内的 `.env.example` 查看环境变量示例。健康检查地址为 `GET /healthz`。

## 业务约定

- 一个额度单位等于半天，全天为两个单位，接口不会使用浮点数表示额度。
- 月度累积按目标月份一次补齐，重复或倒序调用不会重复增加，累计值不会超过年度上限。
- 一条申请可覆盖两个自然年，各年度额度在同一临界区内检查并预占，任一年度不足时不会留下部分占用。
- 批准会把预占额度原子转为已用额度；只有待审批申请能撤回并释放预占。
- 跨年结转要求源年度已经结束、没有待审批占用且目标年度额度已配置，重复调用保持幂等。

接口和请求示例见 [docs/API.md](docs/API.md)，容器与离线验收见 [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)。

## 容器构建

构建脚本默认使用本地 buildx，并通过 `${BUILDER:-default}` 选择 builder。基础镜像、模块缓存和编译缓存必须已经存在；构建使用 `--network none`，缺少缓存时直接失败，不会联网下载。

```bash
BUILDER=default ./build_docker.sh hwj-go-0227:amd64 linux/amd64
BUILDER=default ./build_docker.sh hwj-go-0227:arm64 linux/arm64
```

两个镜像都保留 `/workspace` 完整源码和 Go 工具链，默认进入 Bash，便于在断网容器中测试与检查。
