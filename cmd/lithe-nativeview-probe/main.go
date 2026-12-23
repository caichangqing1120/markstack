package main

/*
#include <stdint.h>
*/
import "C"

// markstack_native_probe_v0 is intentionally not a Lithe plugin entry point.
// It lets the packaging script prove that this repository can produce a
// c-shared artifact before an exact nativeView ABI is agreed with Lithe.
//
//export markstack_native_probe_v0
func markstack_native_probe_v0() C.uint32_t {
	return 0
}

func main() {}
