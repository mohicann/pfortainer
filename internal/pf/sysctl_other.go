//go:build !darwin && !freebsd

package pf

func sysctlRaw(name string, args ...int) ([]byte, bool) { return nil, false }
