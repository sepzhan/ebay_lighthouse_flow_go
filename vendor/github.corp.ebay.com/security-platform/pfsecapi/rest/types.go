package rest

import (
	"fmt"
)

// ServiceError captures the body of the api response if the result is not 200
type ServiceError struct {
	Code int
	Data string
}

func (s ServiceError) Error() string {
	return fmt.Sprintf("code: %d, data: '%v'", s.Code, s.Data)
}

// RestClient defines high level functions for invoking rest apis.
type RestClient interface {
	PutRequest(url string, body []byte, headers map[string]string) ([]byte, error)
	PostRequest(url string, body []byte, headers map[string]string) ([]byte, error)
	GetRequest(url string, headers map[string]string) ([]byte, error)
	DeleteRequest(url string, headers map[string]string) ([]byte, error)
}
