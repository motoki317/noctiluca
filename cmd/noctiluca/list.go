package main

import (
	"database/sql"
	"fmt"

	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
)

func readDatabase(configPath string, read func(*sql.DB) error) error {
	config, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	db, err := repository.OpenReadOnly(config.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := read(db); err != nil {
		return fmt.Errorf("database %s: %w", config.Database.Path, err)
	}
	return nil
}
