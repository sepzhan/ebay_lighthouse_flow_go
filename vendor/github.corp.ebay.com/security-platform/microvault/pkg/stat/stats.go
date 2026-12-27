package stat

import (
	"github.corp.ebay.com/security-platform/microvault/pkg/config"
	"github.corp.ebay.com/security-platform/microvault/pkg/log"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
	"net/http"
)

const (
	statURL = "/stat"
	success = "OK"
)

// Statable defines the health check interface
type Statable interface {
	util.Named
	CheckStat() error
}

// Checker manages the Statable components and handles the health check requests
type Checker interface {
	Register(Statable)
}

type checker struct {
	statables []Statable
}

// NewChecker creates a new health checker
func NewChecker(_ *config.Config, statMux *http.ServeMux) Checker {
	c := &checker{}
	c.initialize(statMux)
	return c
}

func (c *checker) Register(s Statable) {
	c.statables = append(c.statables, s)
}

func (c *checker) initialize(mux *http.ServeMux) {
	mux.HandleFunc(statURL, func(writer http.ResponseWriter, request *http.Request) {
		var err error
		status := http.StatusOK
		msg := success
		for _, s := range c.statables {
			if err = s.CheckStat(); err != nil {
				status = http.StatusInternalServerError
				msg = "health check failed for '" + s.Name() + "': " + err.Error()
				break
			}
		}
		writer.WriteHeader(status)
		if _, err = writer.Write([]byte(msg)); err != nil {
			log.Sugar.Errorf("error sending response for stat check: %s", err)
		}
	})
}
