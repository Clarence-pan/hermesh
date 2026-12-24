//go:build !darwin

package sandbox

// Supported 在非 macOS 上为 false，调用方应降级而不是包装进程。
func Supported() bool { return false }
