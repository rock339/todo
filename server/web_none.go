//go:build !embedweb

package main

import "io/fs"

// 默认构建不内嵌前端，服务从 --web / WEB_DIR 指向的目录读取静态资源，
// 方便 Vite 热更新与测试。发布时用 -tags embedweb 构建单二进制。
var embeddedDist fs.FS
