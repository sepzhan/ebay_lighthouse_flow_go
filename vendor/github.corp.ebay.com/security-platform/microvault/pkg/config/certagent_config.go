package config

import (
	"flag"
	"time"
)

const (
	sdsPath                    = "SDS_PATH"
	certCacheTtl               = "CERT_CACHE_TTL"
	certAgentEnabled           = "CERT_AGENT_ENABLED"
	certPollInterval           = "CERT_POLL_INTERVAL"
	certFilePath               = "CERT_FILE_PATH"
	keyFilePath                = "KEY_FILE_PATH"
	defaultSdsPath             = "/var/sds/sds.sock"
	defaultCertAgentEnabled    = false
	defaultCertPollInterval    = time.Minute * 30
	defaultCertCacheExpiration = time.Hour * 24 * 7
)

// DefineCertAgentConfigFlags defines the certificate agent related configurations.
func DefineCertAgentConfigFlags(flagSet *flag.FlagSet) {
	flagSet.String("sds-path", defaultSdsPath, "the envoy sds(secret discovery service) path which is a unix domain socket path")
	flagSet.Bool("cert-agent-enabled", defaultCertAgentEnabled, "whether enable the cert agent")
	flagSet.Duration("cert-poll-interval", defaultCertPollInterval, "cert polling interval in CertAgent, e.g. 0.5h")
	flagSet.String("cert-file-path", "", "the path to save the downloaded cert file")
	flagSet.String("key-file-path", "", "the path of to save the downloaded key file ")
	flagSet.Int64("cert-cache-ttl", int64(defaultCertCacheExpiration), "cert cache entries time to live in seconds, because cert itself is immutable, so you may want to specify a longer period. for example 7 days.")
}

func (c *Config) CertAgentEnabled() bool {
	if enabled, exist := c.getBoolValue(certAgentEnabled); exist {
		return enabled
	}
	return defaultCertAgentEnabled
}

func (c *Config) CertCacheTtl() time.Duration {
	if intVal, exist := c.getIntValue(certCacheTtl); exist {
		return time.Duration(intVal) * time.Second
	}
	return defaultCertCacheExpiration
}

func (c *Config) CertPollInterval() time.Duration {
	return c.getDurationValue(certPollInterval, defaultCertPollInterval)
}

func (c *Config) CertFilePath() string {
	return c.getStringValue(certFilePath, "")
}

func (c *Config) KeyFilePath() string {
	return c.getStringValue(keyFilePath, "")
}

func (c *Config) SdsPath() string {
	return c.getStringValue(sdsPath, defaultSdsPath)
}
