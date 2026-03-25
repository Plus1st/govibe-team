package db

import "errors"

var (
	ErrNotFound          = errors.New("db: not found")
	ErrVersionConflict   = errors.New("db: version conflict")
	ErrTaskBlocked       = errors.New("db: task dependencies not satisfied")
	ErrDependencyCycle   = errors.New("db: dependency cycle detected")
	ErrAlreadyClaimed    = errors.New("db: task already claimed by another agent")
	ErrInvalidDependency = errors.New("db: invalid dependency")
)
