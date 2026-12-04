//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit

#import <AppKit/AppKit.h>
#include <stdlib.h>

static char *markstackReadClipboardHTML(void) {
	@autoreleasepool {
		NSPasteboard *pb = [NSPasteboard generalPasteboard];
		NSString *html = [pb stringForType:NSPasteboardTypeHTML];
		if (html == nil || html.length == 0) {
			return NULL;
		}
		const char *utf8 = [html UTF8String];
		if (utf8 == NULL) {
			return NULL;
		}
		return strdup(utf8);
	}
}
*/
import "C"

import (
	"os"
	"testing"
	"unsafe"
)

func osReadClipboardHTML() string {
	if os.Getenv("VIVA_HEADLESS") != "" || testing.Testing() {
		return ""
	}
	ptr := C.markstackReadClipboardHTML()
	if ptr == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(ptr))
	return C.GoString(ptr)
}
