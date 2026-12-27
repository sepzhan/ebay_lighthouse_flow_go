// Package microvault wraps the Fidelius secret sidecar (Microvault).
//
// In Kubernetes the sidecar listens on localhost:10000 and requires these
// pod annotations:
//
//	microvault.tess.io/enabled: "true"
//	application.tess.io/managed-secrets: "true"
//
// For local development set the plain env var directly (e.g. MYSQL_PASSWORD)
// and leave the _PATH var unset — GetSecretOrEnv will fall back to it.
package microvault

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	mv "github.corp.ebay.com/security-platform/microvault/pkg/service/microvault"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// GetSecret fetches a Fidelius secret from the Microvault sidecar.
func GetSecret(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	cc, err := grpc.DialContext(ctx, "localhost:10000", //nolint:staticcheck
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return "", fmt.Errorf("microvault: dial: %w", err)
	}
	defer cc.Close()

	mc := mv.NewMicroVaultClient(cc)
	r, err := mc.GetSecret(ctx, &mv.GetSecretRequest{Path: path})
	if err != nil {
		return "", fmt.Errorf("microvault: GetSecret %q: %w", path, err)
	}

	return strings.TrimSpace(r.GetValue()), nil
}

// GetSecretOrEnv fetches from Microvault when pathEnvKey is set; otherwise
// returns os.Getenv(directEnvKey). This keeps local dev working without a sidecar.
//
//	val, err := microvault.GetSecretOrEnv(ctx, "MYSQL_PASSWORD_PATH", "MYSQL_PASSWORD")
func GetSecretOrEnv(ctx context.Context, pathEnvKey, directEnvKey string) (string, error) {
	if path := os.Getenv(pathEnvKey); path != "" {
		return GetSecret(ctx, path)
	}
	return os.Getenv(directEnvKey), nil
}
