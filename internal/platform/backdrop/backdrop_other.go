//go:build !windows

package backdrop

func Supported() bool                       { return false }
func Set(enabled bool, effect string) error { return nil }
