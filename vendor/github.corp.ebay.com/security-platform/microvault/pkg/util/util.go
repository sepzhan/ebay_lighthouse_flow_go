package util

import (
	"crypto"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"github.corp.ebay.com/security-platform/microvault/pkg/log"
	"github.corp.ebay.com/security-platform/pfsecapi/config"
	"github.corp.ebay.com/security-platform/pfsecapi/fidelius"
	"github.corp.ebay.com/security-platform/pfsecapi/patronus"
	"github.corp.ebay.com/security-platform/pfsecapi/protego"
	"github.corp.ebay.com/security-platform/pfsecapi/rest"
	"github.corp.ebay.com/security-platform/pfsecapi/trustfabric"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"
)

var errCodeMap = map[int]codes.Code{
	400: codes.InvalidArgument,
	401: codes.Unauthenticated,
	403: codes.PermissionDenied,
	404: codes.NotFound,
	429: codes.Unavailable,
	502: codes.Unavailable,
	503: codes.Unavailable,
	504: codes.Unavailable,
}

var timeLayouts = []string{time.RFC3339, "2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05-07:00"}

func NewDevClients() (fidelius.FideliusClient, patronus.PatronusClient, protego.ProtegoClient, trustfabric.TrustFabricClient) {
	config := config.NewConfigFromFlagSet(flag.CommandLine)
	trfClient := trustfabric.NewTrustFabricDevClient(config)
	fideliusClient := fidelius.NewFideliusClient(config, trfClient)
	patronusClient := patronus.NewPatronusClient(config, trfClient)
	protegoClient := protego.NewProtegoClient(config, trfClient)
	return fideliusClient, patronusClient, protegoClient, trfClient
}

// ParseDateTime parses the provided datetime in string format to time.Time.
func ParseDateTime(timeStr string) (time.Time, error) {
	s := strings.TrimSpace(timeStr)
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("unable to parse the time string " + timeStr)
}

func Wipe(data []byte) {
	for i := 0; i < len(data); i++ {
		data[i] = 0
	}
	// this is needed to prevent compiler optimization which removes the above loop as there is no read after write
	runtime.KeepAlive(data)
}

func ServiceError(err error) error {
	var e rest.ServiceError
	if errors.As(err, &e) {
		if c, ok := errCodeMap[e.Code]; ok {
			return status.Error(c, e.Data)
		}
	}
	return status.Error(codes.Internal, err.Error())
}

// Dtoi converts decimal array to an integer
func Dtoi(s []byte) (n int) {
	n = 0
	for i := 0; i < len(s); i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}

func Min(a, b int) int {
	if a <= b {
		return a
	}
	return b
}

func Max(a, b int) int {
	if a >= b {
		return a
	}
	return b
}

func PemToPrivateKey(pemData []byte) (crypto.PrivateKey, error) {
	block, _ := pem.Decode(pemData)
	if block == nil {
		return nil, errors.New("pem data does not contain private key block")
	}
	return x509.ParsePKCS1PrivateKey(block.Bytes)
}

func PemToCertificates(pemData []byte) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	rest := pemData
	var block *pem.Block
	for rest != nil {
		block, rest = pem.Decode(rest)
		if block == nil {
			return certs, nil
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, err
		}
		certs = append(certs, cert)
	}
	return certs, nil
}

func WaitForShutdown(delaySeconds int) {
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)

	sig := <-sigCh
	log.Sugar.Warnf("Received %s, delaying shutdown for %d seconds", sig, delaySeconds)

	select {
	case <-time.After(time.Duration(delaySeconds) * time.Second):
		log.Sugar.Warn("Shutdown delay completed")
	case sig = <-sigCh:
		log.Sugar.Warnf("Received second signal %s, exiting immediately", sig)
	}
}
