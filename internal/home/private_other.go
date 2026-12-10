//go:build !unix

package home

func ownPrivateDir(string) bool { return false }
