package config

import (
	"flag"
	"strings"
)

const (
	secretsMountMap = "SECRETS_MOUNT_MAP"
)

// DefineSecretsConfigFlags defines secrets related configuration options
func DefineSecretsConfigFlags(flagSet *flag.FlagSet) {
	flagSet.String("secrets-mount-map", "", "comma separated list of secrets mount "+
		"locations of the form key:value. key value pairs can be files or folders. If only key (source) is provided, "+
		"the same is used as value")
}

func (c *Config) SecretsMountMap() map[string]string {
	volMap := make(map[string]string)
	sv := c.getStringValue(secretsMountMap, "")
	for _, pairs := range strings.Split(strings.TrimSpace(sv), ",") {
		kv := strings.Split(pairs, ":")
		if len(kv) == 0 {
			continue
		}
		var k, v string
		k = strings.TrimSpace(kv[0])
		if len(k) == 0 {
			continue
		}
		if len(kv) > 1 {
			v = strings.TrimSpace(kv[1])
		}
		if len(v) == 0 {
			v = k
		}
		volMap[k] = v
	}
	return volMap
}
