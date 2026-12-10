//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation

#import <Foundation/Foundation.h>
#include <stdlib.h>

static void markstackSetAppleLanguage(const char *code) {
	@autoreleasepool {
		NSUserDefaults *defaults = [NSUserDefaults standardUserDefaults];
		if (code != NULL && code[0] != '\0') {
			NSString *lang = [NSString stringWithUTF8String:code];
			if (lang.length > 0) {
				[defaults setObject:@[lang] forKey:@"AppleLanguages"];
				[defaults synchronize];
				return;
			}
		}
		[defaults removeObjectForKey:@"AppleLanguages"];
		[defaults synchronize];
	}
}
*/
import "C"

import (
	"os"
	"testing"
	"unsafe"
)

func setNativeLocale(language string) {
	if os.Getenv("VIVA_HEADLESS") != "" || testing.Testing() {
		return
	}
	var code string
	switch language {
	case "zh-CN":
		code = "zh-Hans"
	case "zh-TW":
		code = "zh-Hant"
	case "en":
		code = "en"
	case "ja", "ko":
		code = language
	default:
		code = ""
	}
	var cCode *C.char
	if code != "" {
		cCode = C.CString(code)
		defer C.free(unsafe.Pointer(cCode))
	}
	C.markstackSetAppleLanguage(cCode)
}
