package microvault

import (
	"context"
	"github.corp.ebay.com/security-platform/microvault/pkg/cache"
	"github.corp.ebay.com/security-platform/microvault/pkg/client"
	"github.corp.ebay.com/security-platform/microvault/pkg/config"
	"github.corp.ebay.com/security-platform/microvault/pkg/domain"
	"github.corp.ebay.com/security-platform/microvault/pkg/log"
	"github.corp.ebay.com/security-platform/pfsecapi/fidelius"
	"github.corp.ebay.com/security-platform/pfsecapi/patronus"
	"github.corp.ebay.com/security-platform/pfsecapi/protego"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
	"github.corp.ebay.com/security-platform/pfsecapi/util"
	"google.golang.org/grpc"
	"net/http"
)

const (
	localRealm = "local"
)

type microVaultService struct {
	UnimplementedMicroVaultServer
	fidelius         fidelius.FideliusClient
	patronus         patronus.PatronusClient
	protego          protego.ProtegoClient
	trustfabric      trustfabric.TrustFabricClient
	serviceValidator trustfabric.ServiceTokenValidator
	sessionValidator trustfabric.SessionTokenValidator

	c     cache.Cache
	sc    cache.SecurePbCache
	cfg   *config.Config
	ctx   context.Context
	certc cache.Cache
}

// NewService creates a microvault service based on the provided configuration
func NewService(config *config.Config, rpc grpc.ServiceRegistrar, _ *http.ServeMux) (domain.Service, error) {
	m := &microVaultService{cfg: config}
	m.fidelius = client.Fidelius()
	m.patronus = client.Patronus()
	m.trustfabric = client.TrustFabric()
	m.protego = client.Protego()
	m.c = cache.NewSimpleCache(cache.WithTtl(config.CacheTtl()))
	m.sc = cache.NewSimpleSecurePbCache(cache.WithTtl(config.CacheTtl()))
	m.certc = cache.NewSimpleCache(cache.WithTtl(config.CertCacheTtl()))
	if err := initTokenValidators(config, m); err != nil {
		return nil, err
	}
	RegisterMicroVaultServer(rpc, m)
	return m, nil
}

func (m *microVaultService) CheckStat() error {
	return nil
}

func (m *microVaultService) Name() string {
	return "vault"
}

func initTokenValidators(config *config.Config, m *microVaultService) error {
	allowedRealms, err := getAllowedRealms(config)
	if err != nil {
		return err
	}
	log.Sugar.Infof("trustfabric token validator allowed realms: %v", allowedRealms)
	if m.serviceValidator, err = trustfabric.NewServiceTokenValidator(client.PfConfig(),
		trustfabric.WithAllowedRealms(allowedRealms...),
		trustfabric.WithClaimsProvider(trustfabric.NewJwtClaimsProvider(client.TrustFabric()))); err != nil {
		return err
	}
	if m.sessionValidator, err = trustfabric.NewSessionTokenValidator(client.PfConfig(), m.serviceValidator); err != nil {
		return err
	}
	return nil
}

func getAllowedRealms(config *config.Config) ([]string, error) {
	currentRealm, err := client.PfConfig().PodEnv()
	if err != nil {
		return nil, err
	}
	// check if allowed realms specified via arguments
	allowedRealms := config.TfAllowedRealms()
	if allowedRealms == nil || len(allowedRealms) == 0 {
		// determine the allowed realms based on the current running environment
		allowedRealms = trustfabric.GetDefaultAllowedRealms(currentRealm)
		if currentRealm == localRealm {
			// this is required for enabling local jwt key validation
			allowedRealms = append(allowedRealms, localRealm)
		}
	}
	if (trustfabric.IsProductionRealm(currentRealm) || trustfabric.IsSandboxRealm(currentRealm)) &&
		(config.TfAllowDev() || util.SliceContains(allowedRealms, localRealm)) {
		log.Sugar.Warn("trustfabric dev tokens are not accepted for validation in production, pre-production or sandbox environments")
		allowedRealms = filterLocalRealm(allowedRealms)
	} else if config.TfAllowDev() && !(util.SliceContains(allowedRealms, localRealm)) {
		allowedRealms = append(allowedRealms, localRealm)
	}
	return allowedRealms, nil
}

func filterLocalRealm(realms []string) []string {
	var ret []string
	for _, r := range realms {
		if r != localRealm {
			ret = append(ret, r)
		}
	}
	return ret
}
