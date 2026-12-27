package config

import "flag"

const (
	tokenizerEnabled         = "TOKENIZER_ENABLED"
	tokenizerHost            = "TOKENIZER_HOST"
	autoTestTokenizer        = "AUTO_TEST_TOKENIZER"
	defaultTokenizerEnabled  = true
	defaultAutoTestTokenizer = false
)

// DefineTokenizerConfigFlags defines tokenization related to configuration options
func DefineTokenizerConfigFlags(flagSet *flag.FlagSet) {
	flagSet.Bool("tokenizer-enabled", defaultTokenizerEnabled, "enable or disable tokenization capabilities")
	flagSet.String("tokenizer-host", "", "the tokenizer service endpoint")
	flagSet.Bool("auto-test-tokenizer", defaultAutoTestTokenizer, "automatically add the 'test-' prefix to tokenizers in local environment")
}

func (c *Config) TokenizerHost() string {
	return c.getStringValue(tokenizerHost, "")
}

func (c *Config) TokenizerEnabled() bool {
	if enabled, exist := c.getBoolValue(tokenizerEnabled); exist {
		return enabled
	}
	return defaultTokenizerEnabled
}

func (c *Config) AutoTestTokenizer() bool {
	if enabled, exist := c.getBoolValue(autoTestTokenizer); exist {
		return enabled
	}
	return defaultAutoTestTokenizer
}
