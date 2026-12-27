package logger

import "fmt"

var handler Handler

func init() {
	SetHandler(&ConsoleHandler{})
}

// Debug logs the debug messages
func Debug(fmt string, any ...interface{}) {
	if handler != nil {
		handler.Debug(fmt, any...)
	}
}

// Info logs the informational messages
func Info(fmt string, any ...interface{}) {
	if handler != nil {
		handler.Info(fmt, any...)
	}
}

// Warn logs the warning level messages
func Warn(fmt string, any ...interface{}) {
	if handler != nil {
		handler.Warn(fmt, any...)
	}
}

// SetHandler sets the handler that handles the log messages
func SetHandler(h Handler) {
	handler = h
}

type ConsoleHandler struct {
}

func (c *ConsoleHandler) Info(format string, any ...interface{}) {
	fmt.Printf(format, any...)
	fmt.Println()
}

func (c *ConsoleHandler) Warn(format string, any ...interface{}) {
	fmt.Printf(format, any...)
	fmt.Println()
}

func (c *ConsoleHandler) Debug(format string, any ...interface{}) {
	fmt.Printf(format, any...)
	fmt.Println()
}

type NullLogger struct {
}

func (n *NullLogger) Info(format string, any ...interface{}) {
	// empty info logger
}

func (n *NullLogger) Warn(format string, any ...interface{}) {
	// empty warn logger
}

func (n *NullLogger) Debug(format string, any ...interface{}) {
	// empty debug logger
}
