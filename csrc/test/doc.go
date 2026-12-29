//go:build cgo

// Package csrctest 占位：让 Go 工具链接受与 C 测试同目录的包；
// 真正的 C 契约测试仍由 CMake/ctest 与 Makefile 的 csrc-test 运行。
package csrctest

/*
#cgo CFLAGS: -std=c99 -I${SRCDIR}/../include -I${SRCDIR}/../src
*/
import "C"
