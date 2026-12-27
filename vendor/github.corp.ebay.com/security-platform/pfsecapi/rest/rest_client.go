package rest

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"github.corp.ebay.com/security-platform/pfsecapi/logger"
	"io"
	"net/http"
	"strings"
	"time"

	"github.corp.ebay.com/security-platform/pfsecapi/config"
)

// restClientImpl is an implementation of RestClient interface
type restClientImpl struct {
	config     config.Config
	httpClient *http.Client
	sendHook   func(method, url *string, body *[]byte, headers map[string]string) error
}

const (
	HeaderAuthorization = "Authorization"
	ContentType         = "Content-Type"
	ContentTypeJson     = "application/json"
	statusCodeSuccess   = 200
)

// NewRestClient creates a RestClient
func NewRestClient(config config.Config) RestClient {
	return NewRestClientWithHook(config, nil)
}

// NewRestClientWithHook creates a new RestClient with send hook
func NewRestClientWithHook(config config.Config, hookFunc func(*string, *string, *[]byte, map[string]string) error) RestClient {
	rClient := restClientImpl{config: config}
	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: config.TlsInsecure()},
		MaxIdleConnsPerHost: config.HttpMaxIdleConnections(),
	}
	rClient.httpClient = &http.Client{Transport: tr, Timeout: time.Duration(config.HttpRequestTimeout()) * time.Second}
	rClient.sendHook = hookFunc
	return &rClient
}

// sendRequest invokes the provided REST call and returns the response. It also validates the request and response
// for any errors
func (r *restClientImpl) sendRequest(method string, url string, body []byte, headers map[string]string) ([]byte, error) {
	if r.config.DebugEnabled() {
		logger.Debug(url)
	}
	if headers == nil {
		headers = make(map[string]string)
	}
	mPtr, uPtr, bPtr := &method, &url, &body
	// execute any hooks if present
	if r.sendHook != nil {
		if err := r.sendHook(mPtr, uPtr, bPtr, headers); err != nil {
			return nil, err
		}
	}
	*uPtr = strings.TrimSpace(*uPtr)
	if !(strings.HasPrefix(*uPtr, "http://") || strings.HasPrefix(*uPtr, "https://")) {
		return nil, fmt.Errorf("invalid http/https url %s", *uPtr)
	}
	if *bPtr == nil {
		*bPtr = make([]byte, 0)
	}
	reader := bytes.NewReader(*bPtr)
	req, err := http.NewRequest(*mPtr, *uPtr, reader)
	if err != nil {
		return nil, fmt.Errorf("error creating http request for %s. reason :%s", *uPtr, err.Error())
	}

	for headerName, headerValue := range headers {
		req.Header.Set(headerName, headerValue)
	}

	/*
		// dump request for debugging.

			requestDump, err := httputil.DumpRequest(req, true)
			if err != nil {
				glog.Errorf(err.Error())
			} else {
				glog.Errorf(string(requestDump))
			}

		// debug end
	*/

	res, err := r.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error invoking request %s. reason :%s", *uPtr, err.Error())
	}
	defer res.Body.Close()

	/*
		// dump response for debugging.

			respDump, err := httputil.DumpResponse(res, true)
			if err != nil {
				glog.Errorf(err.Error())
			} else {
				glog.Errorf(string(respDump))
			}

		// debug end

	*/

	if res.StatusCode != statusCodeSuccess {
		var body []byte = nil
		if res.ContentLength > 0 {
			body, _ = io.ReadAll(res.Body)
		}
		err := ServiceError{Code: res.StatusCode}
		if body != nil {
			err.Data = string(body)
		}
		return body, err
	}

	contents, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response for %s. reason: %s", *uPtr, err)
	}
	return contents, nil
}

// PutRequest performs a http put request
func (r *restClientImpl) PutRequest(url string, body []byte, headers map[string]string) ([]byte, error) {
	if headers == nil {
		headers = make(map[string]string)
	}

	if _, ok := headers[ContentType]; !ok {
		headers[ContentType] = ContentTypeJson
	}
	return r.sendRequest(http.MethodPut, url, body, headers)
}

// PostRequest performs a http post request
func (r *restClientImpl) PostRequest(url string, body []byte, headers map[string]string) ([]byte, error) {
	if headers == nil {
		headers = make(map[string]string)
	}

	if _, ok := headers[ContentType]; !ok {
		headers[ContentType] = ContentTypeJson
	}
	return r.sendRequest(http.MethodPost, url, body, headers)
}

// GetRequest performs a http get request
func (r *restClientImpl) GetRequest(url string, headers map[string]string) ([]byte, error) {
	return r.sendRequest(http.MethodGet, url, nil, headers)
}

// DeleteRequest performs a http delete request
func (r *restClientImpl) DeleteRequest(url string, headers map[string]string) ([]byte, error) {
	return r.sendRequest(http.MethodDelete, url, nil, headers)
}
