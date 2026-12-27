package config

import "github.com/stretchr/testify/mock"

type MockConfig struct {
	mock.Mock
}

func (m *MockConfig) PodIP() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) PodName() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) AppName() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) PodEnv() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) PodAppInst() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) TrustFabricHost() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) FideliusHost() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) PatronusHost() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) ProtegoPubHost() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) ProtegoSkipCertValidation() bool {
	args := m.Called()
	return args.Bool(0)
}

func (m *MockConfig) TrfGrantFile() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) TrfClientId() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) HttpMaxIdleConnections() int {
	args := m.Called()
	return args.Int(0)
}

func (m *MockConfig) HttpRequestTimeout() int {
	args := m.Called()
	return args.Int(0)
}

func (m *MockConfig) TlsInsecure() bool {
	args := m.Called()
	return args.Bool(0)
}

func (m *MockConfig) DebugEnabled() bool {
	args := m.Called()
	return args.Bool(0)
}

func (m *MockConfig) ServiceTokenIssuer() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) ServiceTokenJwksUrl() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) SessionTokenIssuer() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) SessionTokenJwksUrl() string {
	args := m.Called()
	return args.String(0)
}

func (m *MockConfig) TrfBgRefreshEnabled() bool {
	args := m.Called()
	return args.Bool(0)
}

func (m *MockConfig) HostName() (string, error) {
	args := m.Called()
	return args.String(0), args.Error(1)
}

func (m *MockConfig) ServiceTokenCacheSize() int {
	args := m.Called()
	return args.Int(0)
}
