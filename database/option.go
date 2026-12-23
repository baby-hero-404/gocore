package database

import (
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Option configures Database initialization.
type Option func(*options)

type options struct {
	gormConfig *gorm.Config
	logger     gormlogger.Interface
}

// WithGormConfig allows passing a custom gorm.Config. Connect works on a copy. Without a Logger in it, the
// one from WithLogger or the default one is used.
func WithGormConfig(cfg *gorm.Config) Option {
	return func(o *options) {
		o.gormConfig = cfg
	}
}

// WithLogger allows specifying a custom GORM logger. The default one logs statements with placeholders; set
// ParameterizedQueries in the logger.Config of your own to keep parameter values out of the log.
func WithLogger(l gormlogger.Interface) Option {
	return func(o *options) {
		o.logger = l
	}
}
