# 容器部署与离线验收

## 构建策略

`Dockerfile` 固定使用 Go 1.26.5 官方多架构 manifest digest，设置 `GOTOOLCHAIN=local`，先复制 `go.mod` 与 `go.sum` 建立依赖层，再复制源码。镜像构建阶段在临时源码副本中执行 `go build ./...`，不会运行测试，也不会把生成二进制留在 `/workspace`。

```bash
BUILDER=default ./build_docker.sh hwj-go-0227:amd64 linux/amd64
BUILDER=default ./build_docker.sh hwj-go-0227:arm64 linux/arm64
```

构建命令带有 `--network none`。本地 builder 必须预先具备锁定基础镜像与所需缓存，否则命令会失败并明确显示缺失内容。

## 断网验收

分别对两个架构运行以下检查，镜像标签按实际构建结果替换：

```bash
docker run --rm --platform linux/amd64 --network none hwj-go-0227:amd64 bash -c 'go version; go env GOOS GOARCH GOTOOLCHAIN GOPROXY GOSUMDB; go test ./... -count=1; go build ./...'
docker run --rm --platform linux/arm64 --network none hwj-go-0227:arm64 bash -c 'go version; go env GOOS GOARCH GOTOOLCHAIN GOPROXY GOSUMDB; go test ./... -count=1; go build ./...'
```

预期工具链分别显示 `go version go1.26.5 linux/amd64` 和 `go version go1.26.5 linux/arm64`，`GOTOOLCHAIN` 为 `local`，命令输出中不得出现依赖下载。

## 启动服务

```bash
docker run --rm --network none --env-file .env.example -p 8080:8080 hwj-go-0227:amd64 go run ./cmd/leavequota
```

服务自身不依赖外部网络或数据库。生产部署若需要持久化，应在领域服务外增加存储适配器，而不是复用当前内存状态。
