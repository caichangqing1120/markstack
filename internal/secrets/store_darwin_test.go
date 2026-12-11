package secrets

import "testing"

func TestKeychainQueryHandlesAllocationFailures(t *testing.T) {
	for _, failAt := range []int{0, 1, 2} {
		allocated := 0
		api := &keychainAPI{keys: map[string]uintptr{}, dictionaryCreate: func(uintptr, int, uintptr, uintptr) uintptr {
			if failAt == 0 {
				return 0
			}
			return 1
		}, stringCreate: func(uintptr, *byte, int, uint32, uint8) uintptr {
			allocated++
			if allocated == failAt {
				return 0
			}
			return uintptr(allocated + 1)
		}, dictionarySet: func(dict, key, value uintptr) {
			if dict == 0 || value == 0 {
				t.Error("null dictionary/value sent to CoreFoundation")
			}
		}, release: func(value uintptr) {
			if value == 0 {
				t.Error("CFRelease(NULL)")
			}
		}}
		// Give nonallocated constants nonzero values, as on a real runtime.
		for _, key := range []string{"kSecClass", "kSecClassGenericPassword", "kSecAttrService", "kSecAttrAccount", "kSecUseAuthenticationUI", "kSecUseAuthenticationUIFail"} {
			api.keys[key] = 99
		}
		if query := (keychainStore{}).query(api, "key"); query != 0 {
			t.Errorf("allocation failure returned usable query=%d", query)
		}
	}
}
func TestKeychainQueryAllowsSystemAuthorization(t *testing.T) {
	api := &keychainAPI{keys: map[string]uintptr{"kSecUseAuthenticationUI": 10, "kSecUseAuthenticationUIFail": 11}, dictionaryCreate: func(uintptr, int, uintptr, uintptr) uintptr { return 1 }, stringCreate: func(uintptr, *byte, int, uint32, uint8) uintptr { return 2 }, release: func(uintptr) {}, dictionarySet: func(dict, key, value uintptr) {
		if key == 10 && value == 11 {
			t.Error("query suppresses required system authorization")
		}
	}}
	(keychainStore{}).query(api, "key")
}
