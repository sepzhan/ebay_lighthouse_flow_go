package trustfabric

import "strings"

var realmMap = make(map[string]string)

func init() {
	realmMap["dev"] = "qa"
}

// NormalizedRealm maps the given realm value with the values that are consistent with the java implementation.
func NormalizedRealm(realm string) string {
	r := strings.TrimSpace(strings.ToLower(realm))
	if normalized, ok := realmMap[r]; ok {
		return normalized
	}
	return r
}

func IsProductionRealm(realm string) bool {
	lr := strings.ToLower(realm)
	return lr == "production" || lr == "pre-production"
}

func IsSandboxRealm(realm string) bool {
	lr := strings.ToLower(realm)
	return lr == "sandbox"
}

// IsDevRealm TrustFabric treats 'dev' as the development environment (laptop/desktop). But TESS considers 'dev' as
// the QA environment. In order to work around this we introduce 'local' as the dev realm and internally map 'dev' to
// QA realm.
func IsDevRealm(realm string) bool {
	lr := strings.ToLower(realm)
	return lr == "local"
}

func NonProductionRealms() []string {
	return []string{"staging", "lnp", "qa", "feature"}
}

func ProductionRealms() []string {
	return []string{"production", "pre-production"}
}

func SandboxRealms() []string {
	return []string{"sandbox"}
}

// DevRealms - TrustFabric dev tokens contains realm as 'dev'.
func DevRealms() []string {
	return []string{"dev"}
}

func GetDefaultAllowedRealms(targetRealm string) []string {
	if IsProductionRealm(targetRealm) {
		return ProductionRealms()
	} else if IsSandboxRealm(targetRealm) {
		return SandboxRealms()
	} else if IsDevRealm(targetRealm) {
		return DevRealms()
	} else {
		return NonProductionRealms()
	}
}
