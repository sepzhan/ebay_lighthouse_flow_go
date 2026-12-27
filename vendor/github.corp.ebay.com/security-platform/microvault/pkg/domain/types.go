package domain

import (
	"github.corp.ebay.com/security-platform/microvault/pkg/stat"
	"github.corp.ebay.com/security-platform/microvault/pkg/util"
)

// Service refers to the services running as part of the microvault.
type Service interface {
	stat.Statable
}

type Initializer interface {
	util.Named
	Run() error
}
