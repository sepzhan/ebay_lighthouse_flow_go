package config

import "flag"

const (
	initializers = "INITIALIZERS"
)

// DefineInitializersConfigFlags defines initializers related configuration options
func DefineInitializersConfigFlags(flagSet *flag.FlagSet) {
	flagSet.String("initializers", "", "comma separated names of initializers to enable")
	DefineHostCertConfigFlags(flagSet)
	DefineSecretsConfigFlags(flagSet)
}

func (c *Config) Initializers() string {
	return c.getStringValue(initializers, "")
}
