package main

import "markstack/internal/secrets"

var applicationSecretStore = func() secrets.Store { return secrets.New(secrets.Namespace) }
