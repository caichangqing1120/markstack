//go:build !darwin && !windows && !linux

package secrets

type unavailableStore struct{}

func newNative(string) Store                              { return unavailableStore{} }
func (unavailableStore) Get(string) (string, bool, error) { return "", false, ErrUnavailable }
func (unavailableStore) Set(string, string) error         { return ErrUnavailable }
func (unavailableStore) Delete(string) error              { return ErrUnavailable }
