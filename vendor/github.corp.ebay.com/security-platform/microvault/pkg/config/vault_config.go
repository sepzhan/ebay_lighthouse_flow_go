package config

import (
	"flag"
	"strings"
)

const (
	vaultEnabled        = "VAULT_ENABLED"
	defaultVaultEnabled = true
	defaultTfAllowDev   = false
	tfAllowedRealms     = "TF_ALLOWED_REALMS"
	tfAllowDev          = "TF_ALLOW_DEV"
)

// DefineVaultConfigFlags defines vault related configuration options
func DefineVaultConfigFlags(flagSet *flag.FlagSet) {
	flagSet.Bool("vault-enabled", defaultVaultEnabled, "enable or disable vault capabilities")
	flagSet.String("tf-allowed-realms", "", "comma seperated list of client realms allowed for trustfabric token validation")
	flagSet.Bool("tf-allow-dev", defaultTfAllowDev, "accept requests from clients coming from dev (non-managed clients like laptop)")

}

func (c *Config) VaultEnabled() bool {
	if enabled, exist := c.getBoolValue(vaultEnabled); exist {
		return enabled
	}
	return defaultVaultEnabled
}

func (c *Config) TfAllowedRealms() []string {
	realms := c.getStringValue(tfAllowedRealms, "")
	return strings.FieldsFunc(realms, func(r rune) bool {
		return r == ' ' || r == ','
	})
}

func (c *Config) TfAllowDev() bool {
	if allowed, exist := c.getBoolValue(tfAllowDev); exist {
		return allowed
	}
	return defaultTfAllowDev
}
