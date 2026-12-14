//go:build embedweb

package main

import (
	"embed"
	"io/fs"
)

// 构建单二进制时由 scripts/build.sh 把 dist 复制到 server/webdist，
// 然后执行：go build -tags embedweb -o bin/todo-sync ./server
//
//go:embed all:webdist
var embeddedAssets embed.FS

var embeddedDist fs.FS

func init() {
	if sub, err := fs.Sub(embeddedAssets, "webdist"); err == nil {
		embeddedDist = sub
	}
}
