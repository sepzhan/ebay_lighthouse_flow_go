package config

import (
	"flag"
	"strings"
	"time"
)

/*
*
Defines the application specific configurations.
*/
const (
	tlsEnabled               = "TLS_ENABLED"
	tlsCertPath              = "TLS_CERT_PATH"
	tlsKeyPath               = "TLS_KEY_PATH"
	listenHost               = "LISTEN_HOST"
	listenPort               = "LISTEN_PORT"
	metricsEndpoint          = "METRICS_ENDPOINT"
	metricsPort              = "METRICS_PORT"
	cacheTtl                 = "CACHE_TTL"
	stdLogFilePath           = "LOG_STD_PATH"
	auditLogFilePath         = "LOG_AUDIT_PATH"
	logFileCompressed        = "LOG_FILE_COMPRESSED"
	logFileBackups           = "LOG_FILE_BACKUPS"
	logFileAge               = "LOG_FILE_AGE"
	logFileSize              = "LOG_FILE_SIZE"
	grpcBufferSize           = "GRPC_BUFFER_SIZE"
	servicesEnabled          = "SERVICES_ENABLED"
	exitDelay                = "EXIT_DELAY"
	defaultMetricsEndPoint   = "/metrics"
	defaultLogFileSize       = 32
	defaultLogAge            = 30
	defaultLogBackups        = 3
	defaultLogFileCompressed = false
	defaultTlsEnabled        = false
	defaultListenHost        = "localhost"
	defaultListenPort        = 10000
	defaultMetricsPort       = 8080
	defaultCacheExpiration   = 5 * time.Minute
	defaultGrpcBufferSize    = 16
	defaultServicesEnabled   = true
)

// DefineAppConfigFlags defines the flagset for application related common properties.
func DefineAppConfigFlags(flagSet *flag.FlagSet) {
	flagSet.Bool("tls-enabled", defaultTlsEnabled, "enable tls protocol on the communication channel")
	flagSet.String("tls-cert-path", "", "tls server certificate file path")
	flagSet.String("tls-key-path", "", "tls key file path (not encrypted)")
	flagSet.String("log-std-path", "", "log path for standard log")
	flagSet.String("log-audit-path", "", "log path for audit log")
	flagSet.Int("log-file-size", defaultLogFileSize, "maximum size in megabytes of the log file before it gets rotated")
	flagSet.Int("log-file-age", defaultLogAge, "maximum number of days to retain old log files")
	flagSet.Int("log-file-backups", defaultLogBackups, "maximum number of old log files to retain")
	flagSet.Bool("log-file-compressed", defaultLogFileCompressed, "rotated log files will be compressed using gzip")
	flagSet.String("listen-host", defaultListenHost, "server address to listen")
	flagSet.Int("listen-port", defaultListenPort, "server port for incoming connection")
	flagSet.String("metrics-endpoint", defaultMetricsEndPoint, "prometheus metrics endpoint")
	flagSet.Int("metrics-port", defaultMetricsPort, "prometheus metrics listen port")
	flagSet.Int64("cache-ttl", int64(defaultCacheExpiration), "cache entries time to live in seconds")
	flagSet.Int("grpc-buffer-size", defaultGrpcBufferSize, "grpc receive buffer size in MB")
	flagSet.Bool("services-enabled", defaultServicesEnabled, "enable or disable grpc background services")
	flagSet.Int("exit-delay", 0, "delay in seconds before exiting the application")
}

func (c *Config) LogStdFilePath() string {
	return c.getStringValue(stdLogFilePath, "")
}

func (c *Config) LogAuditFilePath() string {
	return c.getStringValue(auditLogFilePath, "")
}

func (c *Config) LogFileCompressed() bool {
	ret := defaultLogFileCompressed
	if enabled, exist := c.getBoolValue(logFileCompressed); exist {
		ret = enabled
	}
	return ret
}

func (c *Config) LogFileSize() int {
	ret := defaultLogFileSize
	if intVal, exist := c.getIntValue(logFileSize); exist {
		ret = intVal
	}
	return ret
}

func (c *Config) LogFileAge() int {
	ret := defaultLogAge
	if intVal, exist := c.getIntValue(logFileAge); exist {
		ret = intVal
	}
	return ret
}

func (c *Config) LogFileBackups() int {
	ret := defaultLogBackups
	if intVal, exist := c.getIntValue(logFileBackups); exist {
		ret = intVal
	}
	return ret
}

func (c *Config) TlsEnabled() bool {
	ret := defaultTlsEnabled
	if enabled, exist := c.getBoolValue(tlsEnabled); exist {
		ret = enabled
	}
	return ret
}

func (c *Config) TlsCertPath() string {
	return c.getStringValue(tlsCertPath, "")
}

func (c *Config) TlsKeyPath() string {
	return c.getStringValue(tlsKeyPath, "")
}

func (c *Config) ListenHost() string {
	return c.getStringValue(listenHost, defaultListenHost)
}

func (c *Config) ListenPort() int {
	ret := defaultListenPort
	if intVal, exist := c.getIntValue(listenPort); exist {
		ret = intVal
	}
	return ret
}

func (c *Config) MetricsEndPoint() string {
	endpoint := c.getStringValue(metricsEndpoint, defaultMetricsEndPoint)
	if !strings.HasPrefix(endpoint, "/") {
		return "/" + endpoint
	}
	return endpoint
}

func (c *Config) MetricsPort() int {
	ret := defaultMetricsPort
	if intVal, exist := c.getIntValue(metricsPort); exist {
		ret = intVal
	}
	return ret
}

func (c *Config) CacheTtl() time.Duration {
	if intVal, exist := c.getIntValue(cacheTtl); exist {
		return time.Duration(intVal) * time.Second
	}
	return defaultCacheExpiration
}

func (c *Config) GrpcBufferSize() int {
	ret := defaultGrpcBufferSize
	if intVal, exist := c.getIntValue(grpcBufferSize); exist {
		ret = intVal
	}
	return ret
}

func (c *Config) ServicesEnabled() bool {
	ret := defaultServicesEnabled
	if enabled, exist := c.getBoolValue(servicesEnabled); exist {
		ret = enabled
	}
	return ret
}

func (c *Config) ExitDelay() int {
	ret := 0
	if intVal, exist := c.getIntValue(exitDelay); exist {
		ret = intVal
	}
	return ret
}
