//go:build darwin

package updater

func prepareStagedMacOSPayload(payloadPath string) error {
	bundles, err := findStagedPayloadBundles(payloadPath)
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
