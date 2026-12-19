module github.com/forkcloser/go-graphviz/internal/tools/nori

go 1.27.0

require (
	github.com/bufbuild/protocompile v0.14.1
	go.farcloser.world/xos v1.0.0-rc.1.0.20261218041943-1ef59e0080c0
	google.golang.org/protobuf v1.36.12
)

require golang.org/x/sync v0.24.0 // indirect

tool google.golang.org/protobuf/cmd/protoc-gen-go
