package client

import (
	"github.corp.ebay.com/security-platform/microvault/pkg/config"
	"github.corp.ebay.com/security-platform/microvault/pkg/log"
	"github.corp.ebay.com/security-platform/microvault/pkg/stat"
	pfCfg "github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/fidelius"
	"github.corp.ebay.com/security-platform/pfsecapi/logger"
	"github.corp.ebay.com/security-platform/pfsecapi/patronus"
	"github.corp.ebay.com/security-platform/pfsecapi/protego"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
)

var (
	fideliusClient fidelius.FideliusClient
	patronusClient patronus.PatronusClient
	protegoClient  protego.ProtegoClient
	trfClient      trustfabric.TrustFabricClient
	pfConfig       pfCfg.Config
)

// Fidelius provides the fidelius client interface.
func Fidelius() fidelius.FideliusClient {
	return fideliusClient
}

// Patronus provides the Patronus client interface.
func Patronus() patronus.PatronusClient {
	return patronusClient
}

// Protego provides the protego client interface.
func Protego() protego.ProtegoClient {
	return protegoClient
}

// TrustFabric provides the trustfabric client interface.
func TrustFabric() trustfabric.TrustFabricClient {
	return trfClient
}

// PfConfig provides the config used for initializing the platform security services.
func PfConfig() pfCfg.Config {
	return pfConfig
}

type trfStatable struct {
	trf trustfabric.TrustFabricClient
}

func (t *trfStatable) CheckStat() error {
	_, err := t.trf.GetToken()
	return err
}

func (t *trfStatable) Name() string {
	return "trustfabric"
}

// Initialize initializes the platform security client interfaces.
func Initialize(cfg *config.Config, checker stat.Checker) error {
	initializePfSecCustomLogger()
	pfConfig = pfCfg.NewConfigFromValues(cfg.GetAsMap())
	env, err := pfConfig.PodEnv()
	if err != nil {
		return err
	}
	if "local" == env {
		trfClient = trustfabric.NewTrustFabricDevClient(pfConfig)
	} else {
		trfClient = trustfabric.NewTrustFabricClient(pfConfig)
	}
	fideliusClient = fidelius.NewFideliusClient(pfConfig, trfClient)
	patronusClient = patronus.NewPatronusClient(pfConfig, trfClient)
	protegoClient = protego.NewProtegoClient(pfConfig, trfClient)
	// register trustfabric for the health check
	checker.Register(&trfStatable{trfClient})
	return nil
}

type pfSecCustomLogger struct {
}

func (n *pfSecCustomLogger) Info(format string, any ...interface{}) {
	log.Sugar.Infof(format, any...)
}

func (n *pfSecCustomLogger) Warn(format string, any ...interface{}) {
	log.Sugar.Warnf(format, any...)
}

func (n *pfSecCustomLogger) Debug(format string, any ...interface{}) {
	log.Sugar.Debugf(format, any...)
}

func initializePfSecCustomLogger() {
	logger.SetHandler(&pfSecCustomLogger{})
}
