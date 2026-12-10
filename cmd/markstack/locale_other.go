//go:build !darwin || !cgo

package main

func setNativeLocale(string) {}
