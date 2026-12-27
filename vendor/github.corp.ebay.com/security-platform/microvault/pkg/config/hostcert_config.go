package config

import (
	"flag"
	"strings"
)

const (
	hostCertPemCertPath       = "HOSTCERT_PEM_CERT_PATH"
	hostCertPemKeyPath        = "HOSTCERT_PEM_KEY_PATH"
	hostCertP12KeystorePath   = "HOSTCERT_P12_KEYSTORE_PATH"
	hostCertP12TrustStorePath = "HOSTCERT_P12_TRUSTSTORE_PATH"
	hostCertFileFmt           = "HOSTCERT_FILE_FORMAT"
	hostCertFileMode          = "HOSTCERT_FILE_MODE"
	defaultHostCertFileFmt    = "pem"
	defaultHostCertFileMode   = "666"
)

// DefineHostCertConfigFlags defines initializers related configuration options
func DefineHostCertConfigFlags(flagSet *flag.FlagSet) {
	flagSet.String("hostcert-pem-cert-path", "", "file path to store host cert chain")
	flagSet.String("hostcert-pem-key-path", "", "file path to store host cert private key")
	flagSet.String("hostcert-file-format", defaultHostCertFileFmt, "host cert storage format (pem or p12)."+
		" for p12 format, the file will be stored in hostcert-p12-* location and a .pin file containing the store "+
		"password will be generated in the same location")
	flagSet.String("hostcert-p12-keystore-path", "", "pkcs12 store path to store host cert chain including key")
	flagSet.String("hostcert-p12-truststore-path", "", "pkcs12 store path to store host cert singer root CA")
	flagSet.String("hostcert-file-mode", defaultHostCertFileMode, "file permission for the certificate"+
		" and key files in octal format. if length is longer than 3, only the last 3 digits will be used")
}

func (c *Config) HostCertPemCertPath() string {
	return c.getStringValue(hostCertPemCertPath, "")
}

func (c *Config) HostCertPemKeyPath() string {
	return c.getStringValue(hostCertPemKeyPath, "")
}

func (c *Config) HostCertP12KeystorePath() string {
	return c.getStringValue(hostCertP12KeystorePath, "")
}

func (c *Config) HostCertP12TruststorePath() string {
	return c.getStringValue(hostCertP12TrustStorePath, "")
}

func (c *Config) HostCertFileFormat() string {
	return strings.ToLower(c.getStringValue(hostCertFileFmt, defaultHostCertFileFmt))
}

func (c *Config) HostCertFileMode() string {
	return c.getStringValue(hostCertFileMode, defaultHostCertFileMode)
}
