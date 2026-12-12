package domain

import "fmt"

type AppError struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Recoverable bool   `json:"recoverable"`
	Action      string `json:"action,omitempty"`
	BlocksJob   bool   `json:"-"`
}

func (e *AppError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func NewError(code, message string, recoverable bool, action string) *AppError {
	return &AppError{Code: code, Message: message, Recoverable: recoverable, Action: action, BlocksJob: blocksJob(code)}
}

func blocksJob(code string) bool {
	switch code {
	case "MODEL_REQUIRED", "API_KEY_REQUIRED", "CLOUD_PROCESSING_DISABLED", "INSUFFICIENT_EVIDENCE", "INSUFFICIENT_CONCEPT_EVIDENCE", "DIAGNOSTIC_INCOMPLETE":
		return true
	default:
		return false
	}
}
