package skill

import "errors"

var (
	ErrNotFound        = errors.New("Skill data not found")
	ErrVersionConflict = errors.New("技能版本号已存在，请使用更高的版本号")
	ErrConflict        = errors.New("Skill data conflicts with existing data")
	ErrBudget          = errors.New("Skill execution budget exceeded")
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(message string) error { return &ValidationError{Message: message} }
