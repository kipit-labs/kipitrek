//go:build !js

package postgres

import (
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func dialector(dsn string) (gorm.Dialector, error) { return postgres.Open(dsn), nil }
