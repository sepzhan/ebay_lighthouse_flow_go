package util

import "github.com/go-ldap/ldap/v3"

func ParseDn(dnStr string) (map[string]interface{}, error) {
	d, err := ldap.ParseDN(dnStr)
	if err != nil {
		return nil, err
	}
	out := make(map[string]interface{})
	for _, rdn := range d.RDNs {
		for _, attr := range rdn.Attributes {
			if v, ok := out[attr.Type]; ok {
				switch v.(type) {
				case string:
					out[attr.Type] = []string{v.(string), attr.Value}
				case []string:
					out[attr.Type] = append(v.([]string), attr.Value)
				}
			} else {
				out[attr.Type] = attr.Value
			}
		}
	}
	return out, nil
}
