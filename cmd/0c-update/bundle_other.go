//go:build !linux

package main

import "fmt"

// bundle 是 Linux 完整套件的安裝工具（#412）；其他平台各有自己的安裝流程。
func bundleCommand([]string) error { return fmt.Errorf("bundle 只用於 Linux 完整套件") }
