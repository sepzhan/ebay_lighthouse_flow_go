package logger

// Handler api contract for handle log messages from the pfsec api
type Handler interface {
	Debug(fmt string, any ...interface{})
	Info(fmt string, any ...interface{})
	Warn(fmt string, any ...interface{})
}
