# 评测容器入口

`benzhi.Dockerfile` 与项目 `Dockerfile` 逐字一致，使用锁定的 Go 1.26.5 多架构基础镜像，并保留 `/workspace` 中的完整源码和 Go 工具链。构建阶段只执行 `go build ./...`，不会运行测试。

```bash
BUILDER=default ./build_benzhi_docker.sh hwj-go-0227-benzhi:amd64 linux/amd64
docker run --rm --network none hwj-go-0227-benzhi:amd64 bash -c 'go version && go env GOOS GOARCH GOTOOLCHAIN'
```

脚本使用本地缓存并禁用构建网络；缓存不完整时构建应直接失败。评测容器默认启动 Bash，不启动后台服务。
