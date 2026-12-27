package log

import (
	"github.corp.ebay.com/security-platform/microvault/pkg/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
	"io"
	"os"
)

var (
	Sugar *zap.SugaredLogger //*zap.Logger
	Audit *zap.SugaredLogger
	cfg   *config.Config
)

func init() {
	// Default loggers.
	Sugar = zap.S()
	Audit = zap.S()
}

func Initialize(config *config.Config) {
	cfg = config
	InitLogger(zapcore.InfoLevel)
	InitAudit(zapcore.InfoLevel)
	Sugar.Info("logging initialization success")
}

func InitLumberjack(filename string) *lumberjack.Logger {
	hook := lumberjack.Logger{
		Filename:   filename,
		MaxSize:    cfg.LogFileSize(),
		MaxBackups: cfg.LogFileBackups(),
		MaxAge:     cfg.LogFileAge(),
		Compress:   cfg.LogFileCompressed(),
	}
	return &hook
}
func getWriter(filepath string) io.Writer {
	if filepath != "" {
		return InitLumberjack(filepath)
	}
	return os.Stdout
}

func InitLogger(l zapcore.Level) {
	if Sugar != nil {
		l := Sugar.Desugar()
		l.Sync()
	}
	encoderConfig := zapcore.EncoderConfig{
		TimeKey:      "time",
		LevelKey:     "level",
		CallerKey:    "caller",
		MessageKey:   "message",
		LineEnding:   zapcore.DefaultLineEnding,
		EncodeLevel:  zapcore.CapitalLevelEncoder,
		EncodeTime:   zapcore.ISO8601TimeEncoder,
		EncodeCaller: zapcore.ShortCallerEncoder,
	}
	core := zapcore.NewCore(
		zapcore.NewConsoleEncoder(encoderConfig),
		zapcore.AddSync(getWriter(cfg.LogStdFilePath())),
		zap.NewAtomicLevelAt(l),
	)
	logger := zap.New(core)
	defer logger.Sync()
	Sugar = logger.Sugar()
}

func InitAudit(l zapcore.Level) {
	if Audit != nil {
		l := Sugar.Desugar()
		l.Sync()
	}
	encoderConfig := zapcore.EncoderConfig{
		MessageKey: "message",
		TimeKey:    "time",
		LineEnding: zapcore.DefaultLineEnding,
		EncodeTime: zapcore.ISO8601TimeEncoder,
	}
	core := zapcore.NewCore(
		zapcore.NewConsoleEncoder(encoderConfig),
		zapcore.AddSync(getWriter(cfg.LogAuditFilePath())),
		zap.NewAtomicLevelAt(l),
	)
	logger := zap.New(core)
	defer logger.Sync()
	Audit = logger.Sugar()
}
