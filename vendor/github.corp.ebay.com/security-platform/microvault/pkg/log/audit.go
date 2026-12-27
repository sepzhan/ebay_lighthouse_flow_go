package log

import (
	"context"
	"google.golang.org/grpc"
	"time"
)

const (
	successMessage    = "success"
	auditInfoTemplate = "%v, duration: %v, result: %v"
)

// AuditLogUnaryInterceptor provides the audit log for the grpc calls
func AuditLogUnaryInterceptor(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	start := time.Now()
	result := successMessage
	h, err := handler(ctx, req)
	if err != nil {
		result = err.Error()
	}
	Audit.Infof(auditInfoTemplate, info.FullMethod, time.Since(start), result)
	return h, err
}

// AuditLogStreamInterceptor provides the audit logs for the grpc streaming calls
func AuditLogStreamInterceptor(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	start := time.Now()
	result := successMessage
	err := handler(srv, ss)
	if err != nil {
		result = err.Error()
	}
	Audit.Infof(auditInfoTemplate, info.FullMethod, time.Since(start), result)
	return err
}
