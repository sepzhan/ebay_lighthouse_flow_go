package config

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.corp.ebay.com/security-platform/pfsecapi/util"
)

const parseError = "error parsing %v value ('%v') for config '%v': %v"

// DefineFlags defines the configuration flags
func DefineFlags(flagSet *flag.FlagSet) {
	DefineAppConfigFlags(flagSet)
	DefineCertAgentConfigFlags(flagSet)
	DefineVaultConfigFlags(flagSet)
	DefineTokenizerConfigFlags(flagSet)
	DefineInitializersConfigFlags(flagSet)
}

// Config defines the component for handling configuration parameters.
type Config struct {
	values map[string]string
}

// GetAsMap returns the configuration as a key value map
func (c *Config) GetAsMap() map[string]string {
	return c.values
}

// NewConfigFromFlags creates a new Config component from the flagset
func NewConfigFromFlags(flagSet *flag.FlagSet) *Config {
	if !flagSet.Parsed() {
		panic("flags must be parsed before config is initialized")
	}
	cfg := new(Config)
	// get all the passed arguments as map. The key will be in Upper Case letters with '_' separator.
	cfg.values = util.FlagSetToEnvMap(flagSet)
	return cfg
}

// NewConfigFromValues creates new Config using the provided values.
// If the required configuration is not available in the values, system environment value is used.
func NewConfigFromValues(values map[string]string) *Config {
	return &Config{values}
}

func (c *Config) getValue(name string) (string, bool) {
	// check if the value exists in the map
	if val, ok := c.values[name]; ok {
		return val, true
	}
	if value, exist := os.LookupEnv(name); exist {
		return value, true
	}
	return "", false
}

// getIntValue returns the int value of the config requested
func (c *Config) getIntValue(name string) (int, bool) {
	if val, exist := c.getValue(name); exist {
		intVal, err := strconv.Atoi(val)
		if err != nil {
			panic(fmt.Errorf(parseError, "int", val, name, err))
		} else {
			return intVal, true
		}
	}
	return 0, false
}

// getBoolValue returns the bool value of the config requested
func (c *Config) getBoolValue(name string) (bool, bool) {
	if val, exist := c.getValue(name); exist {
		boolVal, err := strconv.ParseBool(val)
		if err != nil {
			panic(fmt.Errorf(parseError, "bool", val, name, err))
		} else {
			return boolVal, true
		}
	}
	return false, false
}

func (c *Config) getStringValue(name, defaultValue string) string {
	ret := defaultValue
	if strValue, exist := c.getValue(name); exist {
		ret = strValue
	}
	return ret
}

func (c *Config) getDurationValue(name string, defaultValue time.Duration) time.Duration {
	ret := defaultValue
	var err error
	if strValue, exist := c.getValue(name); exist {
		ret, err = time.ParseDuration(strValue)
		if err != nil {
			panic(fmt.Errorf(parseError, "duration", strValue, name, err))
		}
	}
	return ret
}
