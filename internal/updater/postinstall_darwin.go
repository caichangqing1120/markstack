//go:build darwin

package updater

func prepareStagedMacOSArtifact(artifactPath string) error {
	bundles, err := findStagedAppBundles(artifactPath)
	if err != nil {
		return err
	}
	for _, bundle := range bundles {
		if err := PrepareMacOSAppBundle(bundle, nil); err != nil {
			return err
		}
	}
	return nil
}
