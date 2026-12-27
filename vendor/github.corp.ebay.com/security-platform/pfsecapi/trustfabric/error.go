package trustfabric

func (t TokenValidationErr) Error() string {
	return t.err.Error()
}

// NewTokenValidationErr creates a new token validation error
func NewTokenValidationErr(err error, serP *ServicePrincipal, sesP *SessionPrincipal) error {
	return TokenValidationErr{err: err, ServicePrincipal: serP, SessionPrincipal: sesP}
}
