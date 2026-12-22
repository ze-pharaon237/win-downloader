//go:build !windows

package assoc

func Set(bool) error         { return nil }
func Get() Status            { return Status{} }
func OpenDefaultApps() error { return nil }
