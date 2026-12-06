//go:build !darwin

package updater

func prepareStagedMacOSPayload(string) error {
	return nil
}
