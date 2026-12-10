package main

import "markstack/internal/secrets"

func init() {
	store := secrets.NewMemory()
	applicationSecretStore = func() secrets.Store { return store }
}
