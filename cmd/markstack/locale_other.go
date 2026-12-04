//go:build !darwin || !cgo

package main

func syncNativeLocale(string) {}
