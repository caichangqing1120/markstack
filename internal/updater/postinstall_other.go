//go:build !darwin

package updater

func prepareStagedMacOSArtifact(string) error {
	return nil
}
