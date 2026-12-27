package util

import (
	"bytes"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"path"
	"reflect"
	"strconv"
	"strings"
)

func IsProduction(env string) bool {
	env = strings.TrimSpace(strings.ToLower(env))
	// should we include pci and rnpci as they are vpc's?
	if env == "production" || env == "prod" || env == "pre-production" || env == "preproduction" ||
		env == "rnpci" || env == "pci" {
		return true
	}
	return false
}

func PrettyJson(data string) string {
	var prettyJSON bytes.Buffer
	json.Indent(&prettyJSON, []byte(data), "", "    ")
	return prettyJSON.String()
}

// ResponseToString converts a http response from byte array to string
func ResponseToString(body []byte, err error) (string, error) {
	if body != nil {
		return string(body), err
	}
	return "", err
}

func PathToUrl(host, apiPath, resPath, suffix string) string {
	res := "/" + apiPath + "/" + resPath
	res = path.Clean(res)
	u, _ := url.Parse(res)
	if suffix != "" {
		u.Path = path.Clean(u.Path + "/" + suffix)
	}
	res = u.String()
	if strings.HasPrefix(host, "http://") || strings.HasPrefix(host, "https://") {
		res = host + res
	} else {
		res = "https://" + host + res
	}
	return res
}

// FlagSetToEnvMap converts the flags to map. The argument names are converted to uppercase and any
// hyphen '-' is converted to underscore '_'. example patronus-host is converted to PATRONUS_HOST in the map
func FlagSetToEnvMap(flagSet *flag.FlagSet) map[string]string {
	cmdOptons := make(map[string]string)
	flagSet.Visit(func(f *flag.Flag) {
		name := strings.Replace(strings.ToUpper(f.Name), "-", "_", -1)
		cmdOptons[name] = f.Value.String()
	})
	return cmdOptons
}

// JsonUnmarshal unmarshal the data to the provided type v. If the unmarshal succeeds the unmarshal'ed object
// is set to the r (which should be a pointer to v)
func JsonUnmarshal(data []byte, v interface{}, r interface{}) (err error) {
	if err = json.Unmarshal(data, v); err == nil {
		reflect.ValueOf(r).Elem().Set(reflect.ValueOf(v))
	}
	return err
}

func Convert(in interface{}, out interface{}) error {
	if data, err := json.Marshal(in); err == nil {
		return json.Unmarshal(data, out)
	} else {
		return err
	}
}

func ParsePrivateKeyFromPEM(p []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(p)
	if block == nil {
		return nil, errors.New("can not decode PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	return key.(*rsa.PrivateKey), nil
}

func SliceContains(slice []string, elem string) bool {
	for _, s := range slice {
		if s == elem {
			return true
		}
	}
	return false
}

func MapHasKey(m map[string]interface{}, key string) bool {
	_, ok := m[key]
	return ok
}

func GetAsInt64(val interface{}) int64 {
	switch val.(type) {
	case int64:
		return val.(int64)
	case float64:
		return int64(val.(float64))
	default:
		intVal, _ := strconv.ParseInt(fmt.Sprintf("%v", val), 10, 64)
		return intVal
	}
}

func RemoveDuplicates(list []string) []string {
	set := make(map[string]string)
	var ret []string
	for _, item := range list {
		if _, ok := set[item]; !ok {
			set[item] = item
			ret = append(ret, item)
		}
	}
	return ret
}
